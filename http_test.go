package shifter_test

import (
	"os"
	"strings"
	"testing"

	"github.com/s4na/shifter"
)

func TestHTTPConversionUsesSource(t *testing.T) {
	src, err := os.ReadFile("testdata/http-go/main.go")
	if err != nil {
		t.Fatal(err)
	}
	changed := strings.NewReplacer("scale", "discount", "value", "total", "(n + 2) * 3", "n - 7").Replace(string(src))
	files, err := shifter.ToRails([]byte(changed))
	if err != nil {
		t.Fatal(err)
	}
	routes := files["config/routes.rb"]
	controller := string(files["app/controllers/numbers_controller.rb"])
	if !strings.Contains(string(routes), "/discount/:n") || !strings.Contains(controller, "total: (n - 7)") {
		t.Fatalf("unexpected conversion: %s\n%s", routes, controller)
	}
	edited := strings.Replace(controller, "n - 7", "n - 8", 1)
	back, err := shifter.FromRails(routes, []byte(edited))
	if err != nil || !strings.Contains(string(back), `"total": (n - 8)`) {
		t.Fatalf("edited expression: %v %s", err, back)
	}

	for _, invalid := range []string{
		strings.Replace(changed, "GET /discount", "POST /discount", 1),
		strings.Replace(changed, "10, 32", "10, 64", 1),
		strings.Replace(changed, "n - 7", "n / 2", 1),
	} {
		if _, err := shifter.ToRails([]byte(invalid)); err == nil {
			t.Errorf("accepted unsupported Go source: %s", invalid)
		}
	}
	for _, invalid := range []string{
		strings.Replace(controller, "calc_discount", "calc_other", 1),
		strings.Replace(controller, "status: 400", "status: 422", 1),
		strings.Replace(controller, `"invalid number\n"`, `'invalid number\n'`, 1),
		strings.Replace(controller, "n - 7", "n % 2", 1),
		strings.Replace(controller, "n - 7", "42", 1),
	} {
		if _, err := shifter.FromRails(routes, []byte(invalid)); err == nil {
			t.Errorf("accepted unsupported controller: %s", invalid)
		}
	}
}
