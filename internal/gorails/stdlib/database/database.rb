# frozen_string_literal: true

class ShiftedProgram
  SQL_NO_ROWS = StandardError.new("sql: no rows in result set").freeze
  SQL_TX_DONE = StandardError.new("sql: transaction already completed").freeze
  SQL_FAILURE = StandardError.new("sql: operation failed").freeze
  Database = Struct.new(:driver, :connection, :transaction, :closed, :cursors)
  SQLTransaction = Struct.new(:db, :context)
  SQLResult = Struct.new(:changes, :last_id)
  SQLRows = Struct.new(:db, :statement, :result, :cursor, :current, :context, :error, :closed)
  SQLRow = Struct.new(:data, :error)

  def database_adapter
    db = Database.new(ENV.fetch("SHIFTER_DRIVER", "sqlite3"), nil, nil, false, {})
    (@databases ||= []) << db
    db
  end

  # The program is request-local. A deferred rollback may have run
  # already, but even a failed handler must release its cursors and DB.
  def close_adapters
    @databases&.each { |db| close_database(db) }
    @databases = []
  end

  def database_call(db, name, args)
    case name
    when "Close"
      raise Unsupported unless db.is_a?(Database) && args.empty?
      close_database(db)
    when "Begin", "BeginTx"
      raise Unsupported unless db.is_a?(Database)
      begin_transaction(db, name, args)
    when "Commit", "Rollback"
      raise Unsupported unless db.is_a?(SQLTransaction) && args.empty?
      finish_transaction(db, name)
    when "QueryRow", "QueryRowContext", "Query", "QueryContext", "Exec", "ExecContext"
      mode = name.delete_suffix("Context")
      ctx = args.first if name != mode
      database_query(db, mode, name == mode ? args : args.drop(1), ctx)
    else
      raise Unsupported
    end
  end

  def open_database(db)
    name = ENV.fetch("SHIFTER_DATABASE")
    raise ArgumentError if name.empty?
    case db.driver
    when "sqlite3"
      require "sqlite3"
      client = SQLite3::Database.new(name)
      client.busy_timeout = 3000
      client.execute("PRAGMA foreign_keys = ON")
      db.connection = client
    when "mysql"
      host = ENV.fetch("SHIFTER_DB_HOST")
      port = Integer(ENV.fetch("SHIFTER_DB_PORT", "3306"), 10)
      check_destination(host, port)
      require "mysql2"
      db.connection = Mysql2::Client.new(
        host: host, port: port, username: ENV.fetch("SHIFTER_DB_USER"),
        password: ENV.fetch("SHIFTER_DB_PASSWORD", ""), database: name,
        connect_timeout: 3, read_timeout: 3, write_timeout: 3, encoding: "utf8mb4"
      )
    else
      raise ArgumentError
    end
  rescue StandardError
    client&.close
    raise
  end

  def close_database(db)
    return if db.closed
    failure = finish_transaction(db.transaction, "Rollback") if db.transaction
    db.closed = true
    db.cursors.values.each { |rows| close_cursor(rows) }
    db.connection&.close
    failure
  rescue StandardError
    SQL_FAILURE
  end

  def begin_transaction(db, name, args)
    raise Unsupported unless name == "BeginTx" ? args.size == 2 && args.last.nil? : args.empty?
    return [nil, SQL_FAILURE] if db.closed || db.transaction
    ctx = args.first
    return [nil, ctx.err] if ctx&.err
    open_database(db) unless db.connection
    if db.driver == "sqlite3"
      db.connection.execute("BEGIN IMMEDIATE")
    else
      db.connection.query("START TRANSACTION")
    end
    db.transaction = SQLTransaction.new(db, ctx)
    [db.transaction, nil]
  rescue Unsupported
    raise
  rescue LoadError, StandardError
    [nil, SQL_FAILURE]
  end

  def finish_transaction(tx, name)
    db = tx.db
    return SQL_TX_DONE unless tx.equal?(db.transaction)
    db.transaction = nil
    failure = tx.context&.err if name == "Commit"
    name = "Rollback" if failure
    db.cursors.values.each { |rows| close_cursor(rows) }
    if db.driver == "sqlite3"
      db.connection.execute(name.upcase)
    else
      db.connection.query(name.upcase)
    end
    failure
  rescue StandardError
    # A failed commit can leave a transaction open. Never reuse it.
    close_database(db)
    SQL_FAILURE
  end

  def database_query(handle, mode, args, ctx)
    tx = handle if handle.is_a?(SQLTransaction)
    db = tx ? tx.db : handle
    return query_error(mode, tx ? SQL_TX_DONE : SQL_FAILURE) if db.closed || !tx.equal?(db.transaction)
    ctx ||= tx&.context
    return query_error(mode, ctx.err) if ctx&.err
    return query_error(mode, tx.context.err) if tx&.context&.err
    query, *binds = args
    raise Unsupported unless query.is_a?(String) && !query.include?("\0")
    open_database(db) unless db.connection
    return query_error(mode, ctx.err) if ctx&.err
    values = binds.map { |x| sql_parameter(x) }
    if db.driver == "sqlite3"
      statement = db.connection.prepare(sqlite_statement(query))
      raise ArgumentError unless statement.remainder.to_s.strip.empty? && statement.bind_parameter_count == values.length
      result = statement.execute(*values)
    else
      statement = db.connection.prepare(query)
      raise ArgumentError unless statement.param_count == values.length
      result = statement.execute(*values, as: :array, cast_booleans: false)
    end
    if mode == "Exec"
      result.each { |_| } if result && db.driver == "sqlite3"
      stats = if db.driver == "sqlite3"
                SQLResult.new(db.connection.changes, db.connection.last_insert_row_id)
              else
                SQLResult.new(statement.affected_rows, statement.last_id)
              end
      return [stats, nil]
    end
    raise ArgumentError unless result
    rows = SQLRows.new(db, statement, result, result.to_enum(:each), nil, ctx)
    db.cursors[rows.object_id] = rows
    statement = nil # the cursor now owns it
    return [rows, nil] if mode == "Query"
    row = advance_cursor(rows) ? SQLRow.new(rows.current) : SQLRow.new(nil, rows.error)
    close_cursor(rows)
    row
  rescue Unsupported
    raise
  rescue LoadError, StandardError
    query_error(mode, SQL_FAILURE)
  ensure
    statement&.close unless statement&.closed?
  end

  def query_error(mode, err)
    mode == "QueryRow" ? SQLRow.new(nil, err) : [nil, err]
  end

  # Only adapt simple placeholder-only MySQL upserts. Text in a string
  # literal or a comment must never be mistaken for a conflict clause.
  def sqlite_statement(query)
    if query.match?(/\A\s*SELECT\b/i)
      return query.sub(/\s+FOR\s+UPDATE\s*;?\s*\z/i, "")
    end
    match = /\A(\s*INSERT\s+INTO\s+\w+\s*\(\s*\w+(?:\s*,\s*\w+)*\s*\)\s*
              VALUES\s*\(\s*\?(?:\s*,\s*\?)*\s*\))\s+ON\s+DUPLICATE\s+KEY\s+UPDATE\s+
              (\w+\s*=\s*\?(?:\s*,\s*\w+\s*=\s*\?)*\s*;?\s*)\z/ix.match(query)
    match ? "#{match[1]} ON CONFLICT DO UPDATE SET #{match[2]}" : query
  end

  def sql_parameter(x, depth = 0)
    raise ArgumentError if depth > 128
    return sql_parameter(x.read.call, depth + 1) if x.is_a?(Ref)
    if x.is_a?(Row) && SQL_NULL.key?(x.type)
      x = x.fields["Valid"] ? x.fields.fetch(SQL_NULL.fetch(x.type).first) : nil
    end
    case x
    when true then 1
    when false then 0
    when String, Float, Integer, nil then x
    else raise ArgumentError
    end
  end
end
