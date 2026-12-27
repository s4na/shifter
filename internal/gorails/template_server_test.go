package gorails

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

const labelHandlers = `package main
import (
 "embed"
 "log/slog"
 "net"
 "net/http"
 "text/template"
 "time"
)

//go:embed assets/*
var designs embed.FS

type Swatch struct { Ink string }

func label(book *template.Template) http.HandlerFunc {
 return func(dst http.ResponseWriter, req *http.Request) {
  ink := req.PathValue("ink")
  if ink == "blank" {
   http.Error(dst, "choose a color", http.StatusBadRequest)
   return
  }
  dst.Header().Set("X-Layout", "wide")
  dst.WriteHeader(http.StatusAccepted)
  if err := book.ExecuteTemplate(dst, "wide.txt", Swatch{Ink:ink}); err != nil {
   slog.Error("layout failed")
  }
 }
}

type Meter struct { http.ResponseWriter; Pieces, Octets int }
func (m *Meter) Write(piece []byte) (int, error) {
 m.Pieces++
 size, problem := m.ResponseWriter.Write(piece)
 m.Octets += size
 return size, problem
}

func measure(draw http.HandlerFunc) http.HandlerFunc {
 return func(dst http.ResponseWriter, req *http.Request) {
  began := time.Now()
  meter := &Meter{ResponseWriter:dst}
  draw(meter, req)
  peer, port, err := net.SplitHostPort(req.RemoteAddr)
  if err != nil { peer = "unknown" }
  slog.Info("print", "pieces", meter.Pieces, "octets", meter.Octets,
   "peer", peer, "port", port, "elapsed", time.Since(began))
 }
}
`

// Share the same initialization and routing between the input server and
// an in-process Go probe. Neither side of this test opens a listening socket.
const labelSetup = `
 slog.SetDefault(slog.New(slog.NewJSONHandler(os.Stderr, nil)))
 book, err := template.ParseFS(designs, "assets/*")
 if err != nil { panic(err) }
 mux := http.NewServeMux()
 mux.HandleFunc("GET /labels/{ink}", measure(label(book)))
`

const labelServer = `package main
import ("log/slog"; "net/http"; "os"; "text/template")
func main() {` + labelSetup + `
 port := os.Getenv("LABEL_PORT")
 if port == "" { port = "5721" }
 http.ListenAndServe(":"+port, mux)
}
`

const labelProbe = `package main
import ("encoding/json"; "log/slog"; "net/http"; "net/http/httptest"; "os"; "text/template")
func main() {` + labelSetup + `
 out := json.NewEncoder(os.Stdout)
 for _, path := range os.Args[1:] {
  req := httptest.NewRequest("GET", path, nil)
  req.RemoteAddr = "[2001:db8::7]:5478"
  rec := httptest.NewRecorder()
  mux.ServeHTTP(rec, req)
  out.Encode(map[string]any{"code":rec.Code, "layout":rec.Result().Header.Get("X-Layout"), "body":rec.Body.String()})
 }
}
`

const labelRack = `
client = Rack::MockRequest.new(Rails.application)
ARGV.each do |path|
  res = client.get(path, "HTTP_HOST" => "localhost", "REMOTE_ADDR" => "2001:db8::7", "REMOTE_PORT" => "5478")
  puts JSON.generate(code: res.status, layout: res["X-Layout"].to_s, body: res.body.dup.force_encoding("UTF-8"))
end
`

func TestTemplateServer(t *testing.T) {
	src := t.TempDir()
	if err := os.Mkdir(filepath.Join(src, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"go.mod":            "module example.test/labels\n\ngo 1.26\n",
		"labels.go":         labelHandlers,
		"main.go":           labelServer,
		"assets/narrow.txt": "unused",
		"assets/wide.txt":   "色 {{.Ink}} #{7 * 6}\n",
	} {
		if err := os.WriteFile(filepath.Join(src, name), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	dest := generatedAPI(t, src)
	// The probe is a test driver, never part of the converter input.
	if err := os.WriteFile(filepath.Join(src, "probe.go"), []byte(labelProbe), 0600); err != nil {
		t.Fatal(err)
	}
	goApp := exec.CommandContext(t.Context(), "go", "run", "-mod=readonly", "labels.go", "probe.go")
	goApp.Dir, goApp.Env = src, append(os.Environ(), "GOWORK=off", "GOPROXY=off")
	rails := exec.CommandContext(t.Context(), "ruby", "-rrack/mock", "-r./config/environment", "-e", labelRack)
	rails.Dir = dest
	for _, cmd := range []*exec.Cmd{goApp, rails} {
		checkLabels(t, cmd)
	}
}

func checkLabels(t *testing.T, cmd *exec.Cmd) {
	t.Helper()
	cases := []struct {
		path         string
		code, pieces int
		layout, body string
	}{
		{"/labels/ochre", 202, 3, "wide", "色 ochre #{7 * 6}\n"},
		{"/labels/blank", 400, 1, "", "choose a color\n"},
		{"/labels/%E9%9D%92", 202, 3, "wide", "色 青 #{7 * 6}\n"},
	}
	for _, tc := range cases {
		cmd.Args = append(cmd.Args, tc.path)
	}
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%s: %v\n%s\n%s", cmd.Path, err, out, &stderr)
	}
	replies, logs := json.NewDecoder(bytes.NewReader(out)), json.NewDecoder(&stderr)
	for _, tc := range cases {
		var response struct {
			Code         int
			Layout, Body string
		}
		if err := replies.Decode(&response); err != nil || response.Code != tc.code || response.Layout != tc.layout || response.Body != tc.body {
			t.Fatalf("%s %s: response %+v, %v\n%s", cmd.Path, tc.path, response, err, &stderr)
		}
		var record struct {
			Time                   time.Time
			Level, Msg, Peer, Port string
			Pieces, Octets         int
			Elapsed                *int64
		}
		if err := logs.Decode(&record); err != nil || record.Time.IsZero() || record.Level != "INFO" || record.Msg != "print" ||
			record.Peer != "2001:db8::7" || record.Port != "5478" || record.Pieces != tc.pieces || record.Octets != len(tc.body) ||
			record.Elapsed == nil || *record.Elapsed < 0 {
			t.Fatalf("%s %s: log %+v, %v", cmd.Path, tc.path, record, err)
		}
	}
	if replies.Decode(new(any)) != io.EOF || logs.Decode(new(any)) != io.EOF {
		t.Fatalf("%s: unexpected extra response or log", cmd.Path)
	}
}
