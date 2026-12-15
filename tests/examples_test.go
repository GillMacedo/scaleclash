package tests

import (
	"strings"
	"testing"
)

func TestShopHasTwoProblems(t *testing.T) {
	r := runTool(t, "-fail", "examples/shop")
	if r.code != 1 {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	for _, want := range []string{"PINNED  examples/shop/app.yaml:10  Deployment/api", "PINNED  examples/shop/app.yaml:47  Deployment/worker", "2 problems."} {
		if !strings.Contains(r.stdout, want) {
			t.Errorf("missing %q in\n%s", want, r.stdout)
		}
	}
	if strings.Contains(r.stdout, "Deployment/web") {
		t.Errorf("web leaves the count to its HPA and must not be reported\n%s", r.stdout)
	}
}

func TestFixedIsQuiet(t *testing.T) {
	r := runTool(t, "-fail", "examples/fixed")
	if r.code != 0 || !strings.Contains(strings.Join(strings.Fields(r.stdout), " "), "No workload sets a replica count that an autoscaler owns.") {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
}

func TestRemovingReplicas(t *testing.T) {
	r := runTool(t, "-fail", "-before", "examples/shop", "examples/fixed")
	if r.code != 1 || strings.Count(r.stdout, "REMOVED  ") != 2 {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	// Comparing the fixed manifests with themselves finds nothing.
	r = runTool(t, "-fail", "-before", "examples/fixed", "examples/fixed")
	if r.code != 0 {
		t.Fatalf("exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
}

// The manifests used against a real kube-apiserver in tests/cluster.
func TestClusterManifests(t *testing.T) {
	cases := []struct {
		args []string
		code int
		want string
	}{
		{[]string{"-fail", "tests/cluster/web.yaml"}, 1, "PINNED  tests/cluster/web.yaml:6  Deployment/web"},
		{[]string{"-fail", "tests/cluster/web-fixed-range.yaml"}, 0, "No workload sets"},
		{[]string{"-fail", "tests/cluster/web-noreplicas.yaml"}, 0, "No workload sets"},
		{[]string{"-fail", "-before", "tests/cluster/web.yaml", "tests/cluster/web-noreplicas.yaml"}, 1, "REMOVED  tests/cluster/web-noreplicas.yaml:1  Deployment/web"},
	}
	for _, c := range cases {
		r := runTool(t, c.args...)
		if r.code != c.code || !strings.Contains(r.stdout, c.want) {
			t.Errorf("%v: exit %d\n%s%s", c.args, r.code, r.stdout, r.stderr)
		}
	}
}
