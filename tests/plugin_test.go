package tests

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const skillPath = "../plugin/skills/checking-pinned-replicas/SKILL.md"

// TestInstalledPlugin copies plugin/ to a directory outside this module, the
// way Claude Code installs it, and runs it with the command the skill uses.
// The plugin has no go.mod, so it must build from its .go files alone.
func TestInstalledPlugin(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("run.sh is a POSIX shell script")
	}
	dir := t.TempDir()
	root := filepath.Join(dir, "scaleclash")
	err := filepath.WalkDir("../plugin", func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel("../plugin", p)
		target := filepath.Join(root, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	skill, err := os.ReadFile(skillPath)
	if err != nil {
		t.Fatal(err)
	}
	const runLine = `sh "${CLAUDE_PLUGIN_ROOT}/scripts/run.sh" /tmp/rendered.yaml`
	if !strings.Contains(string(skill), runLine) {
		t.Fatalf("SKILL.md doesn't contain the run line this test uses:\n%s", runLine)
	}
	shop, _ := filepath.Abs("../examples/shop/app.yaml")
	line := strings.Replace(runLine, "/tmp/rendered.yaml", "-fail '"+shop+"'", 1)
	cmd := exec.Command("sh", "-c", line)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CLAUDE_PLUGIN_ROOT="+root, "GOFLAGS=", "TMPDIR="+dir)
	b, err := cmd.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 1 || !strings.Contains(string(b), "2 problems.") {
		t.Fatalf("the installed plugin gave %v:\n%s", err, b)
	}
	// Exit 3 must come through run.sh unchanged.
	cmd = exec.Command("sh", "-c", strings.Replace(runLine, "/tmp/rendered.yaml", "-fail /dev/null", 1))
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "CLAUDE_PLUGIN_ROOT="+root, "GOFLAGS=", "TMPDIR="+dir)
	b, err = cmd.CombinedOutput()
	if ee, ok := err.(*exec.ExitError); !ok || ee.ExitCode() != 3 {
		t.Fatalf("run.sh on /dev/null gave %v:\n%s", err, b)
	}
}

func TestManifests(t *testing.T) {
	var plugin struct{ Name, Version string }
	var market struct {
		Name    string
		Plugins []struct{ Name, Source string }
	}
	for p, v := range map[string]any{"../plugin/.claude-plugin/plugin.json": &plugin, "../.claude-plugin/marketplace.json": &market} {
		data, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, v); err != nil {
			t.Fatalf("%s: %v", p, err)
		}
	}
	if plugin.Name != "scaleclash" || plugin.Version != "0.1.0" {
		t.Errorf("plugin.json: %+v", plugin)
	}
	if market.Name != "scaleclash-marketplace" || len(market.Plugins) != 1 || market.Plugins[0].Name != "scaleclash" || market.Plugins[0].Source != "./plugin" {
		t.Errorf("marketplace.json: %+v", market)
	}
	src, _ := os.ReadFile("../plugin/scripts/main.go")
	if !strings.Contains(string(src), `const version = "0.1.0"`) {
		t.Error("main.go version doesn't match plugin.json")
	}
	skill, _ := os.ReadFile(skillPath)
	if !strings.HasPrefix(string(skill), "---\nname: checking-pinned-replicas\ndescription: ") {
		t.Error("SKILL.md front matter")
	}
	changelog, _ := os.ReadFile("../CHANGELOG.md")
	if !strings.Contains(string(changelog), "## [0.1.0]") {
		t.Error("CHANGELOG.md has no [0.1.0] section")
	}
}
