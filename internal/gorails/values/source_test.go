package values

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func runRuby(t *testing.T, test string) []byte {
	t.Helper()
	dir := t.TempDir()
	for name, body := range Files() {
		if err := os.WriteFile(filepath.Join(dir, name), body, 0600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("ruby", "-r./values", "-r./values_json", "-e", test)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(out))
	}
	return out
}

type mark struct {
	Z     int    `json:"z,string"`
	Label string `json:"caption"`
	Skip  int    `json:"-"`
	Count int
}

type example struct {
	mark
	Count   int
	Buffer  []byte
	Group   []int
	Missing []int
	Blank   string `json:",omitempty"`
	Meta    map[int]any
	Doc     json.RawMessage
}

func TestJSONMatchesGo(t *testing.T) {
	want, err := json.Marshal(example{
		mark: mark{Z: -2, Label: "雪<&>\u2028", Count: 1}, Count: 7,
		Buffer: []byte{0, 252}, Group: []int{},
		Meta: map[int]any{2: true, 11: 1.0e-6, 3: 1.0e-7},
		Doc:  json.RawMessage(`{ "left": 1.00, "right": ["a b", null] }`),
	})
	if err != nil {
		t.Fatal(err)
	}
	got := runRuby(t, `
class ShiftedProgram
  def example
    @types = {
      "mark" => [["Z","int","z,string",false], ["Label","string","caption",false],
                 ["Skip","int","-",false], ["Count","int",nil,false], ["hidden","int",nil,false]],
      "Example" => [["mark","mark",nil,true], ["Count","int",nil,false],
                    ["Buffer","[]byte",nil,false], ["Group","[]int",nil,false],
                    ["Missing","[]int",nil,false], ["Blank","string",",omitempty",false],
                    ["Meta","map[int]any",nil,false], ["Doc","json.RawMessage",nil,false]]
    }
    m = literal("mark", [[nil, -2], [nil, "雪<&>\u2028"], [nil, 9], [nil, 1]])
    x = literal("Example", [["mark", m], ["Count", 7], ["Group", literal("[]int", [])],
      ["Meta", literal("map[int]any", [[2, true], [11, 1e-6], [3, 1e-7]])],
      ["Buffer", literal("[]byte", [[nil,0], [nil,252]])],
      ["Doc", cast("json.RawMessage", '{ "left": 1.00, "right": ["a b", null] }')]])
    write_field(m, "Z", 99)
    raise unless field?(x,"Z") && read_field(x,"Z")==-2 && read_field(x,"Count")==7
    print encode_json(x)
  end
end
ShiftedProgram.new.example
`)
	if !bytes.Equal(got, want) {
		t.Fatalf("Ruby %s, Go %s", got, want)
	}
}

func TestDecodeIntoTypedDestinations(t *testing.T) {
	runRuby(t, `
class ShiftedProgram
  def read_as(text, kind, stream: false)
    v = zero(kind)
    err = decode_json(text, Ref.new(-> {v}, ->(x) {v=x}, kind), stream: stream)
    raise err if err
    v
  end

  def example
    @types = {
      "Entry" => [["Value","int16","number",false]],
      "Stats" => [["Entry","*Entry",nil,true], ["Nested", "[]Entry",nil,false]],
      "Payload" => "map[string]json.RawMessage"
    }
    data = read_as('{"a":1, "a":2, "extra":[ 1, 2 ], "n":-2.031e-2}', "Payload")
    raise unless index(data,"extra") == "[ 1, 2 ]" && index(data,"n") == "-2.031e-2"
    raise unless read_as(index(data,"a"),"int")==2
    val = read_as('{"NuMbEr":5,"nested":[{"number":9}],"unmatched":false}', "Stats")
    raise unless read_field(val,"Value")==5 && read_field(index(read_field(val,"Nested"),0),"Value")==9
    write_field(val,"Value",10)
    raise unless encode_json(val)=='{"number":10,"Nested":[{"number":9}]}'
    raise unless read_as('null',"int")==0 && read_as("[]","[]int")==[] && read_as("null","[]int").nil?
    raise unless read_as('1 2',"int",stream: true)==1
    raise unless read_as('"\ud800\ud83d\ude03"',"string")=="\ufffd😃"
    raise unless read_as('"APw="',"[]byte")=="\x00\xfc".b
    [nil, "", "1x", "--2", "65536", "1 2", "0.0", "1e0", '"2"', "true", "[3,]", "[2]"].each do |bad|
      called = false
      failure = decode_json(bad, Ref.new(-> {0}, ->(_) {called=true}, "int16"))
      raise if called || !failure.is_a?(StandardError)
    end
  end
end
ShiftedProgram.new.example
`)
}

func TestValueOperations(t *testing.T) {
	runRuby(t, `
class ShiftedProgram
  def example
    @types = {"Unit"=>[["v","int",nil,false]], "Scores"=>"map[string]Unit"}
    table = make_value("Scores", 8)
    raise unless index_pair(nil,"a","map[string]bool")==[false,false]
    absent, ok = index_pair(table, "a")
    raise if ok || read_field(absent,"v")!=0
    write_field(absent,"v",7)
    store(table,"a",absent)
    write_field(absent,"v",0)
    write_field(index(table,"a"),"v",12)
    pairs(table).each { |_, item| write_field(item,"v",8) }
    raise unless read_field(index(table,"a"),"v")==7
    refs = literal("map[string]*Unit", [["a", absent]])
    write_field(index(refs,"a"),"v",12)
    raise unless read_field(absent,"v")==12
    raise unless check_type(absent,"Unit")==[absent,true] && !check_type(nil,"*Unit").last
    raise unless zero("sql.NullBool").fields == {"Bool"=>false, "Valid"=>false}
    xs = make_value("[]Unit",2)
    write_field(index(xs,0),"v",3)
    pairs(xs).each { |_, item| write_field(item,"v",8) }
    raise unless pairs(xs).map{|i, x| [i,read_field(x,"v")]}.to_a==[[0,3],[1,0]]
    raise unless literal("[]int",[[2,5],[nil,6]]) == [0,0,5,6]
    raise unless index("あ",0)==227 && pairs("あz").to_a==[[0,12354],[3,122]]
    raise unless pairs(cast("[]byte","あ")).to_a==[[0,227],[1,129],[2,130]]
    raise unless cast("uint8",-1)==255 && cast("int8",128)==-128
    raise unless cast("json.RawMessage",nil).nil? && cast("[]byte",nil).nil?
    raise unless divide(-7,3)==-2 && divide(7,-3)==-2 && divide(-7,-3)==2
  end
end
ShiftedProgram.new.example
`)
}
