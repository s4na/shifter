# frozen_string_literal: true
require_relative "values"
require_relative "database"
require_relative "scan"
require_relative "adapters"

class ShiftedProgram
  TestContext = Struct.new(:err)

  def database_check
    @types = {}
    ctx = TestContext.new
    db = adapter("*sql.DB")
    query = ->(name, *args) { external_call(db, name, args) }
    row = ->(sql, *args) { query.call("QueryRowContext", ctx, sql, *args) }
    run = ->(sql, *args) {
      result, error = query.call("ExecContext", ctx, sql, *args)
      raise error if error
      result
    }
    value = ->(r, *refs) { external_call(r, "Scan", refs) }
    values = [0, "", false, zero("sql.NullBool")]
    refs = values.each_index.map { |i| Ref.new(-> {values[i]}, ->(x) {values[i] = x}) }
    run.call("CREATE TABLE tiles(n INTEGER PRIMARY KEY, ink TEXT UNIQUE, dark INT, matte INT)")
    note = "a? ' with a quote"
    result = run.call("INSERT INTO tiles VALUES (?,?,?,?)", 9, note, true, nil)
    raise unless external_call(result, "RowsAffected", []) == [1, nil]
    raise unless external_call(result, "LastInsertId", []) == [9, nil]
    first = row.call("SELECT * FROM tiles WHERE ink=?", note)
    raise if value.call(first, *refs)
    raise unless value.call(first, *refs).equal?(SQL_NO_ROWS)
    raise unless values == [9, note, true, zero("sql.NullBool")]
    none = row.call("SELECT ink FROM tiles WHERE n=?", 1)
    raise if external_call(none, "Err", [])
    raise unless value.call(none, refs[1]).equal?(external_value("sql", "ErrNoRows"))
    invalid = row.call("SELECT ink FROM unknown")
    raise unless external_call(invalid, "Err", []).equal?(SQL_FAILURE)
    raise unless value.call(invalid, refs[1]).equal?(SQL_FAILURE)
    raise unless value.call(row.call("SELECT NULL"), refs[0]) == SQL_FAILURE
    narrow = Ref.new(-> {0}, ->(x) {raise "overflow #{x}"}, "int8")
    raise unless value.call(row.call("SELECT 128"), narrow) == SQL_FAILURE
    raise unless value.call(row.call("SELECT 3"), refs[2]) == SQL_FAILURE
    raise unless query.call("Exec", "DELETE FROM tiles WHERE n=?").last == SQL_FAILURE
    raise unless query.call("Exec", "DELETE FROM tiles; SELECT 1").last == SQL_FAILURE

    tx, err = query.call("BeginTx", ctx, nil)
    raise err if err
    queued = external_call(tx, "QueryRow", ["SELECT n FROM tiles FOR UPDATE"])
    raise if value.call(queued, refs[0])
    raise if external_call(tx, "Exec", ["UPDATE tiles SET n=0"]).last
    raise unless external_call(tx, "Exec", ["INSERT INTO tiles(n) VALUES (0)"]).last
    raise if external_call(tx, "Rollback", [])
    raise if value.call(row.call("SELECT n FROM tiles"), refs[0])
    raise unless values[0] == 9
    next_tx, err = query.call("Begin")
    raise err if err
    sql = "INSERT INTO tiles(n,ink) VALUES (?,?) ON DUPLICATE KEY UPDATE matte=?"
    raise if external_call(next_tx, "Exec", [sql, 9, note, true]).last
    raise if external_call(next_tx, "Commit", [])
    raise unless external_call(next_tx, "Rollback", []) == SQL_TX_DONE
    raise if value.call(row.call("SELECT matte FROM tiles"), refs[3])
    raise unless values[3].fields == {"Valid"=>true,"Bool"=>true}

    run.call("INSERT INTO tiles(n,ink) VALUES (?,?)", 4, "gray")
    rows, err = query.call("QueryContext", ctx, "SELECT n,ink FROM tiles ORDER BY n")
    raise err if err
    found = []
    while external_call(rows, "Next", [])
      raise if value.call(rows, *refs.first(2))
      found << values.first(2)
    end
    raise unless found == [[4, "gray"], [9, note]]
    raise if external_call(rows, "Err", []) || external_call(rows, "Close", [])
    raise unless value.call(rows, *refs.first(2)) == SQL_FAILURE

    active, err = query.call("BeginTx", ctx, nil)
    raise err if err
    raise if external_call(active, "Exec", ["DELETE FROM tiles"]).last
    ctx.err = StandardError.new
    raise unless external_call(active, "Commit", []).equal?(ctx.err)
    raise unless value.call(row.call("SELECT 1"), refs[0]).equal?(ctx.err)
    ctx.err = nil
    raise if value.call(row.call("SELECT COUNT(*) FROM tiles"), refs[0])
    raise unless values[0] == 2
    query.call("Query", "SELECT 1")
    close_adapters
    raise unless db.closed && db.cursors.empty?
    raise unless query.call("Exec", "DELETE FROM tiles").last
  ensure
    close_adapters
  end
end

ENV["SHIFTER_DRIVER"] = "sqlite3"
ENV["SHIFTER_DATABASE"] = ":memory:"
ShiftedProgram.new.database_check
