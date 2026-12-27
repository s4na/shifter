package values

import "testing"

func TestJSONPointerDestinations(t *testing.T) {
	runRuby(t, `
class ShiftedProgram
  def check
    @types = {}
    slot = new_reference("*int")
    raise if decode_json("7", slot)
    p = deref(slot)
    raise unless p.is_a?(Ref) && p.type == "int" && deref(p) == 7
    p.write.call(9)
    raise unless encode_json(slot) == "9"
    raise if decode_json("12", slot)
    raise unless p.equal?(deref(slot)) && deref(p) == 12
    raise if decode_json("null", p)
    raise unless deref(p) == 12
    raise if decode_json("null", slot)
    raise unless deref(slot).nil? && deref(p) == 12
    raise if decode_json("5", slot)
    raise if deref(slot).equal?(p)
    raise unless encode_json(slot) == "5" && deref(p) == 12
  end
end
ShiftedProgram.new.check
`)
}

func TestJSONPointerFields(t *testing.T) {
	runRuby(t, `
class ShiftedProgram
  def check
    @types = {
      "Badge" => [["Code", "*int", "code,omitempty", false]],
      "Card" => [["Badge", "*Badge", nil, true], ["Token", "**int", nil, false],
                 ["Scores", "[]*int", nil, false], ["Other", "map[string]*int", nil, false]]
    }
    target = new_reference("Card")
    first = '{"code":0,"Token":5,"Scores":[3,null],"Other":{"a":2}}'
    raise if decode_json(first, target)
    row = deref(target)
    badge = read_field(row, "Badge")
    code = read_field(row, "Code")
    token = read_field(row, "Token")
    score = read_field(row, "Scores").first
    other = read_field(row, "Other").fetch("a")
    raise unless badge.is_a?(Ref) && badge.type == "Badge"
    raise unless code.type == "int" && deref(code) == 0
    raise unless token.type == "*int" && deref(deref(token)) == 5
    raise unless encode_json(row) == first
    second = '{"code":1,"Token":4,"Scores":[6],"Other":{"a":8}}'
    raise if decode_json(second, target)
    raise unless read_field(deref(target), "Badge").equal?(badge)
    raise unless deref(code) == 1 && deref(deref(token)) == 4
    raise unless deref(score) == 6 && deref(other) == 2
    raise unless encode_json(target) == second
    raise if decode_json('{"code":null,"Token":null}', target)
    raise unless encode_json(target) == '{"Token":null,"Scores":[6],"Other":{"a":8}}'
    raise unless deref(code) == 1 && deref(deref(token)) == 4
  end
end
ShiftedProgram.new.check
`)
}

func TestJSONPointerInInterface(t *testing.T) {
	runRuby(t, `
class ShiftedProgram
  def check
    @types = {}
    p = new_reference("int")
    box = new_reference("any", p)
    raise if decode_json("17", box)
    raise unless deref(box).equal?(p) && deref(p) == 17
    raise if decode_json("null", box)
    raise unless deref(box).nil? && deref(p) == 17
    slot = new_reference("*int", p)
    box.write.call(slot)
    raise if decode_json("null", box)
    raise unless deref(box).equal?(slot) && deref(slot).nil? && deref(p) == 17
  end
end
ShiftedProgram.new.check
`)
}
