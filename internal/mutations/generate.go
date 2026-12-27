package mutations

import (
	"encoding/json"
	"fmt"
	"strings"
)

func Generate(report Report, partial bool) (map[string][]byte, error) {
	if len(report.Mutations) == 0 {
		return nil, fmt.Errorf("変換できる書き込みがありません")
	}
	if !partial && len(report.Issues) > 0 {
		return nil, fmt.Errorf("未対応の書き込みが %d 件あります。出力先を省略して内容を確認してください", len(report.Issues))
	}
	var out strings.Builder
	out.WriteString(`# frozen_string_literal: true

require "active_record"

module ShiftedMutations
  STATEMENTS = {
`)
	seen := map[string]bool{}
	for _, call := range report.Mutations {
		if seen[call.Name] || call.Name == "" || validate(call.SQL, len(call.Args)) != "" {
			return nil, fmt.Errorf("invalid mutation report")
		}
		seen[call.Name] = true
		fmt.Fprintf(&out, "    %s => [%s, %d].freeze,\n", rubyString(call.Name), rubyString(call.SQL), len(call.Args))
	}
	out.WriteString(`  }.freeze

  # Authorization, transaction boundaries and affected-row checks belong
  # to the caller. Never use request data to choose a statement.
  def self.apply(name, *values, allow_write: false)
    raise ArgumentError, "explicit write permission required" unless true.equal?(allow_write)
    sql, count = STATEMENTS.fetch(name)
    raise ArgumentError, "wrong bind count" unless values.length == count
    binds = values.map do |value|
      type = ActiveRecord::Type::Value.new
      case value
      when Integer
        raise RangeError, "expected a signed 64-bit integer" unless (-2**63...2**63).cover?(value)
      when Float
        raise RangeError, "expected a finite number" unless value.finite?
      when String
        if value.encoding == Encoding::BINARY
          type = ActiveRecord::Type::Binary.new
        elsif !value.valid_encoding? || ![Encoding::UTF_8, Encoding::US_ASCII].include?(value.encoding)
          raise ArgumentError, "expected UTF-8 text or binary data"
        end
      else
        raise ArgumentError, "expected a SQLite scalar" unless [nil, true, false].include?(value)
      end
      ActiveRecord::Relation::QueryAttribute.new(nil, value, type)
    end
    ActiveRecord::Base.with_connection do |connection|
      raise ArgumentError, "SQLite required" unless connection.adapter_name == "SQLite"
      # SQLite can roll back on a constraint violation while Active Record
      # still thinks the surrounding transaction is open.
      unless connection.transaction_open? && connection.raw_connection.transaction_active?
        raise ArgumentError, "active transaction required"
      end
      connection.exec_update(sql, "Shifted mutation", binds)
    end
  end
end
`)
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return nil, err
	}
	return map[string][]byte{
		"mutations.json":       append(data, '\n'),
		"shifted_mutations.rb": []byte(out.String()),
	}, nil
}

// Keep interpolation syntax in SQL string literals inert in generated Ruby.
func rubyString(s string) string {
	data, _ := json.Marshal(s)
	return strings.ReplaceAll(string(data), "#", "\\#")
}
