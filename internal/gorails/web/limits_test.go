package web

import (
	"testing"

	"github.com/s4na/shifter/internal/gorails/program"
)

func TestLimitReaderBudget(t *testing.T) {
	checkWeb(t, string(program.Files()["functions.rb"])+`
app = ShiftedProgram.allocate
read = ->(r) { app.invoke("io", "ReadAll", r) }
limit = ->(r,n) { app.invoke("io", "LimitReader", r, n) }
source = StringIO.new("abcdef")
reader = limit.call(source, 2)
raise unless read.call(reader) == ["ab", nil]
raise unless read.call(reader) == ["", nil]
raise unless read.call(limit.call(source, -1)) == ["", nil]
raise unless read.call(source) == ["cdef", nil]

short = Class.new(StringIO) do
  def read(n)
    super([n, 1].min)
  end
end
source = short.new("雪abc")
inner = limit.call(source, 4)
outer = limit.call(inner, 2)
raise unless read.call(outer) == ["雪".b.byteslice(0,2), nil]
raise unless read.call(outer) == ["", nil]
raise unless read.call(inner) == ["雪a".b.byteslice(2,2), nil]
raise unless read.call(inner) == ["", nil]
raise unless read.call(source) == ["bc", nil]

source = StringIO.new("12345")
inner = limit.call(source, 2)
outer = limit.call(inner, 4)
raise unless read.call(outer) == ["12", nil]
raise unless read.call(outer) == ["", nil]
raise unless read.call(source) == ["345", nil]
`)
}

func TestMaxBytesReaderBudget(t *testing.T) {
	checkWeb(t, string(program.Files()["functions.rb"])+`
app = ShiftedProgram.allocate
read = ->(r) { app.invoke("io", "ReadAll", r) }
limit = ->(r,n) { app.invoke("io", "LimitReader", r, n) }
strict = ->(r,n) { app.invoke("http", "MaxBytesReader", nil, r, n) }
source = StringIO.new("abcdefgh")
reader = strict.call(source, 5)
raise unless read.call(limit.call(reader, 2)) == ["ab", nil]
text, err = read.call(reader)
raise unless text == "cde" && err
again, failure = read.call(reader)
raise unless again.empty? && failure.equal?(err)
raise unless read.call(source) == ["gh", nil]

source = StringIO.new("xyz")
reader = strict.call(source, 2)
raise unless read.call(limit.call(reader, 2)) == ["xy", nil] && source.pos == 2
raise unless read.call(reader).last && source.pos == 3
source = StringIO.new("xyz")
reader = strict.call(limit.call(source, 2), 2)
raise unless read.call(reader) == ["xy", nil]
raise unless read.call(reader) == ["", nil] && source.pos == 2

source = StringIO.new("123456")
inner = strict.call(source, 2)
outer = strict.call(inner, 4)
text, err = read.call(outer)
raise unless text == "12" && err && read.call(outer).last.equal?(err)
raise unless read.call(inner).last.equal?(err) && source.pos == 3
raise unless read.call(strict.call(StringIO.new("x"), -1)).last
raise unless read.call(strict.call(StringIO.new(""), 0)) == ["", nil]
`)
}
