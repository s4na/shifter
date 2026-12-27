package railsserver

import (
	"fmt"
	"strings"

	"github.com/s4na/shifter/internal/app/endpoint"
)

// Use Active Record only for the return trip of a Rails mutation. Keep the
// database closed for writes until explicitly enabled by the operator.
const enableActiveRecord = `require "active_record"
SHIFTED_WRITES = ENV["SHIFTER_WRITE"] == "1"
if SHIFTED_WRITES
  mode = SQLite3::Database.open(SHIFTED_DATABASE, readonly: true) { |db| db.get_first_value("PRAGMA journal_mode") }
  ActiveRecord::Base.establish_connection(adapter: "sqlite3", database: SHIFTED_DATABASE,
    flags: SQLite3::Constants::Open::READWRITE, timeout: 5000,
    pragmas: { foreign_keys: true, journal_mode: mode })
end
`

func writeRailsMutation(b, models *strings.Builder, e endpoint.Spec, index int) {
	w := e.Write
	klass := fmt.Sprintf("ShiftedRecord%d", index)
	fmt.Fprintf(models, "class %s < ActiveRecord::Base\n  self.table_name = %s\n", klass, rubyQuote(w.Table))
	for _, name := range w.RequiredStrings {
		fmt.Fprintf(models, "  validates %s, presence: true\n", rubyQuote(name))
	}
	models.WriteString("end\n")
	b.WriteString(`    return head(:service_unavailable) unless SHIFTED_WRITES
    return head(:bad_request) unless request.query_string.empty?
`)
	findFirst := len(w.RequiredStrings) > 0 && w.Action == "update"
	if w.Filter != nil {
		b.WriteString(`    return head(415) unless request.media_type == "application/json"
    return head(413) if request.content_length.to_i > 1_048_576
    input = ActionController::Parameters.new(request.request_parameters)
`)
		if !findFirst {
			b.WriteString(filteredAttributes(w))
		}
	}
	fmt.Fprintf(b, "    body = %s.transaction do\n", klass)
	if w.Action == "create" {
		fmt.Fprintf(b, "      record = %s.create!(attrs)\n", klass)
	} else {
		fmt.Fprintf(b, "      record = %s.find(request.path_parameters.fetch(%s.to_sym))\n", klass, rubyQuote(w.PathKey))
		if findFirst {
			for line := range strings.Lines(filteredAttributes(w)) {
				b.WriteString("  " + line)
			}
		}
		if w.Action == "update" {
			b.WriteString("      record.update!(attrs)\n")
		} else {
			b.WriteString("      record.destroy!\n")
		}
	}
	if w.Record {
		b.WriteString("      record.to_json\n")
	} else {
		b.WriteString("      \"\"\n")
	}
	fmt.Fprintf(b, "    end\n    reply(%d, %s, body)\n", e.Status, rubyQuote(e.ContentType))
	if len(w.RequiredStrings) > 0 {
		fmt.Fprintf(b, "  rescue ActiveRecord::RecordInvalid => e\n    reply(422, %s, e.record.errors.to_json)\n", rubyQuote(e.ContentType))
	}
	b.WriteString(`  rescue ActionController::ParameterMissing, ActionDispatch::Http::Parameters::ParseError
    head :bad_request
  rescue ActiveRecord::RecordNotFound
    head :not_found
  rescue ActiveRecord::ActiveRecordError
    head :internal_server_error
`)
}

func filteredAttributes(w *endpoint.Write) string {
	var b strings.Builder
	fields, root, _ := endpoint.Permitted(*w.Filter)
	keys := make([]string, len(fields))
	for i, f := range fields {
		keys[i] = rubyQuote(f.Key)
	}
	if w.Filter.Mode == "expect" {
		fmt.Fprintf(&b, "    attrs = input.expect(%s => [%s])\n", rubyQuote(root), strings.Join(keys, ", "))
	} else {
		fmt.Fprintf(&b, "    object = input.require(%s)\n    return head(:bad_request) unless object.is_a?(ActionController::Parameters)\n    attrs = object.permit(%s)\n", rubyQuote(root), strings.Join(keys, ", "))
	}
	fmt.Fprintf(&b, "    return head(:bad_request) unless (attrs.keys - [%s]).empty?\n", strings.Join(keys, ", "))
	return b.String()
}
