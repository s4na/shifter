package values

import (
	"bytes"
	"encoding/json"
	"testing"
)

func TestJSONStringOptionMatchesGo(t *testing.T) {
	type Units uint16
	type Detail struct{ Index int }
	type Form struct {
		Count   *Units         `json:",string"`
		Note    string         `json:",string"`
		Flag    bool           `json:",string"`
		Ratio   float64        `json:",string"`
		List    []int          `json:",string"`
		Tags    map[string]int `json:",string"`
		Item    Detail         `json:",string"`
		Bytes   []byte         `json:",string"`
		Dynamic any            `json:",string"`
		Nested  **Units        `json:",string"`
		Missing *Units         `json:",string"`
		Space   []int          `json:",string,omitempty"`
	}
	units := Units(17)
	ptr := &units
	want, err := json.Marshal(Form{
		Count: ptr, Note: "x<y", Flag: true, Ratio: 2.5, List: []int{3}, Tags: map[string]int{"k": 6},
		Item: Detail{8}, Bytes: []byte("abc"), Dynamic: 9, Nested: &ptr,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := runRuby(t, `
class ShiftedProgram
  def check
    schema = {"Count"=>"*Units", "Note"=>"string", "Flag"=>"bool", "Ratio"=>"float64",
              "List"=>"[]int", "Tags"=>"map[string]int", "Item"=>"Detail", "Bytes"=>"[]byte",
              "Dynamic"=>"any", "Nested"=>"**Units", "Missing"=>"*Units"}
    @types = {
      "Units" => "uint16", "Detail" => [["Index", "int", nil, false]],
      "Form" => schema.map { |k,v| [k,v,",string",false] } + [["Space","[]int",",string,omitempty",false]]
    }
    count = new_reference("Units", 17)
    row = literal("Form", [["Count",count], ["Note","x<y"], ["Flag",true], ["Ratio",2.5],
      ["List",[3]], ["Tags",{"k"=>6}], ["Item",literal("Detail", [["Index",8]])],
      ["Bytes","abc".b], ["Dynamic",9], ["Nested",new_reference("*Units",count)]])
    wire = encode_json(row)
    print wire
    copy = new_reference("Form")
    raise if decode_json(wire, copy)
    raise unless encode_json(copy) == wire
    ['{"List":"[1]"}', '{"Tags":"{}"}', '{"Item":"{}"}', '{"Count":1}', '{"Flag":true}'].each do |bad|
      raise unless decode_json(bad, new_reference("Form"))
    end
  end
end
ShiftedProgram.new.check
`)
	if !bytes.Equal(got, want) {
		t.Fatalf("Ruby %s, Go %s", got, want)
	}
}
