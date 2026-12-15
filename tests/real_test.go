package tests

import (
	"strings"
	"testing"
)

// Real chart output, rendered with helm template (see each file's header).
func TestRealCharts(t *testing.T) {
	r := runTool(t, "-fail", "tests/testdata/real/akto-mini-testing-keda.yaml")
	if r.code != 1 || !strings.Contains(r.stdout, "PINNED  tests/testdata/real/akto-mini-testing-keda.yaml:234  Deployment/t-akto-mini-testing") ||
		!strings.Contains(r.stdout, "ScaledObject\n  t-akto-mini-testing-scaled-object") {
		t.Errorf("akto: exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	r = runTool(t, "-fail", "tests/testdata/real/akto-mini-runtime.yaml")
	if r.code != 1 || !strings.Contains(r.stdout, "PINNED  tests/testdata/real/akto-mini-runtime.yaml:176  Deployment/r-akto-mini-runtime-mini-runtime") {
		t.Errorf("akto runtime: exit %d\n%s%s", r.code, r.stdout, r.stderr)
	}
	for _, f := range []string{"podinfo-hpa.yaml", "keycloakx-hpa.yaml"} {
		r := runTool(t, "-fail", "tests/testdata/real/"+f)
		if r.code != 0 || !strings.Contains(r.stdout, "Found 1 HorizontalPodAutoscaler scaling 1\nworkload. No workload sets") {
			t.Errorf("%s: exit %d\n%s%s", f, r.code, r.stdout, r.stderr)
		}
	}
}
