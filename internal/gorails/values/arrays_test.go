package values

import "testing"

func TestFixedArrayStorage(t *testing.T) {
	runRuby(t, `
class ShiftedProgram
  def exercise
    @types = {"Pair" => "[2]int", "Line" => [["Cells", "[4096]int", nil, false]]}
    pair = new_reference("Pair")
    raise unless decode_json("[7,8,9]", pair).nil?
    original = deref(pair)
    raise unless encode_json(original) == "[7,8]"
    duplicate, ok = check_type(original, "Pair")
    raise unless ok
    store(duplicate, 0, 10)
    raise unless encode_json(original) == "[7,8]"
    raise unless decode_json("[6]", pair).nil?
    raise unless encode_json(deref(pair)) == "[6,0]"
    raise unless make_value("[]*Line", 245).all?(&:nil?)
    raise unless make_value("[][]Line", 245).all?(&:nil?)
    begin
      make_value("[]Line", 245)
    rescue Unsupported
      return
    end
    raise "accepted excessive allocation through a nested field"
  end
end
ShiftedProgram.new.exercise
`)
}
