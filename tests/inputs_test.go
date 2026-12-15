package tests

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Outputs of failed runs that end up in a file when a pipeline doesn't stop
// on errors, such as helm template > rendered.yaml.
var failedRuns = map[string]string{
	"helm template error": "Error: execution error at (shop/templates/validate.yaml:19:4): Cannot run scalable targets without an object storage backend.\n\nUse --debug flag to render out invalid YAML\n",
	"kustomize error":     "error: accumulating resources: accumulation err='accumulating resources from 'base': '/src/base' must resolve to a file': no such file or directory\n",
	"kubectl error":       "error: error validating \"app.yaml\": error validating data: [apiVersion not set, kind not set]; if you choose to ignore these errors, turn validation off with --validate=false\n",
	"go build error":      "# example.com/shop\n./main.go:12:2: undefined: render\nexit status 1\n",
	"html error page":     "<!DOCTYPE html>\n<html><head><title>502 Bad Gateway</title></head></html>\n",
}

// badVersions returns broken copies of a real file.
func badVersions(t *testing.T, path string) map[string][]byte {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	v := map[string][]byte{
		"empty":       {},
		"garbage":     {0x7f, 'E', 'L', 'F', 0x02, 0x01, 0x00, 0xff, 0xfe, 0x00, 0x13},
		"text":        []byte("lorem ipsum dolor sit amet\n"),
		"first half":  data[:len(data)/2],
		"cut at line": cutAtLine(data),
	}
	for k, s := range failedRuns {
		v[k] = []byte(s)
	}
	return v
}

// cutAtLine cuts a file after the scaleTargetRef: line of its first
// autoscaler, at a line break.
func cutAtLine(data []byte) []byte {
	i := strings.Index(string(data), "scaleTargetRef:\n")
	return data[:i+len("scaleTargetRef:\n")]
}

func write(t *testing.T, dir, name string, data []byte) string {
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, data, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func expectUntrusted(t *testing.T, what string, args ...string) {
	t.Helper()
	for _, fail := range []bool{false, true} {
		a := args
		if fail {
			a = append([]string{"-fail"}, args...)
		}
		r := runTool(t, a...)
		if r.code != 3 || r.stdout != "" || !strings.Contains(r.stderr, "No result") {
			t.Errorf("%s (-fail %v): exit %d, want 3 with no result\nstdout: %s\nstderr: %s", what, fail, r.code, r.stdout, r.stderr)
		}
	}
}

// Each side of a comparison, broken in turn with the other side real.
func TestBrokenInputs(t *testing.T) {
	dir := t.TempDir()
	shop, _ := filepath.Abs("../examples/shop/app.yaml")
	fixed, _ := filepath.Abs("../examples/fixed/app.yaml")
	for name, data := range badVersions(t, fixed) {
		p := write(t, dir, "cur-"+strings.ReplaceAll(name, " ", "-")+".yaml", data)
		expectUntrusted(t, "current "+name, p)
		expectUntrusted(t, "current "+name+" with real -before", "-before", shop, p)
	}
	for name, data := range badVersions(t, shop) {
		p := write(t, dir, "before-"+strings.ReplaceAll(name, " ", "-")+".yaml", data)
		if name == "cut at line" {
			// The broken file is only the old side here, so cut it inside a
			// workload instead: an autoscaler isn't needed in old files.
			data = data[:strings.Index(string(data), "      containers:")]
			p = write(t, dir, "before-cut-workload.yaml", data)
		}
		expectUntrusted(t, "before "+name+" with real current", "-before", p, fixed)
	}
}

func TestBadPaths(t *testing.T) {
	dir := t.TempDir()
	expectUntrusted(t, "missing path", filepath.Join(dir, "nope.yaml"))
	expectUntrusted(t, "empty directory", dir)
	write(t, dir, "notes.txt", []byte("not yaml\n"))
	expectUntrusted(t, "directory without manifests", dir)
	chart := filepath.Join(dir, "chart")
	os.MkdirAll(filepath.Join(chart, "templates"), 0o755)
	write(t, chart, "Chart.yaml", []byte("apiVersion: v2\nname: x\nversion: 0.1.0\n"))
	expectUntrusted(t, "unrendered chart", chart)
	expectUntrusted(t, "-before missing", "-before", filepath.Join(dir, "nope"), "examples/fixed")
}
