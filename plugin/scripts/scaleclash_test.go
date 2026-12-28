package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func deployment(name, ns, replicas string) string {
	s := "apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: " + name + "\n"
	if ns != "" {
		s += "  namespace: " + ns + "\n"
	}
	s += "spec:\n"
	if replicas != "" {
		s += "  replicas: " + replicas + "\n"
	}
	return s + "  selector:\n    matchLabels: {app: " + name + "}\n  template:\n    metadata:\n      labels: {app: " + name + "}\n    spec:\n      containers:\n        - name: app\n          image: example.com/app:1\n"
}

func hpa(name, ns, target string, min, max string) string {
	s := "apiVersion: autoscaling/v2\nkind: HorizontalPodAutoscaler\nmetadata:\n  name: " + name + "\n"
	if ns != "" {
		s += "  namespace: " + ns + "\n"
	}
	s += "spec:\n  scaleTargetRef:\n    apiVersion: apps/v1\n    kind: Deployment\n    name: " + target + "\n"
	if min != "" {
		s += "  minReplicas: " + min + "\n"
	}
	return s + "  maxReplicas: " + max + "\n"
}

func scaledObject(name, target, min, max string) string {
	s := "apiVersion: keda.sh/v1alpha1\nkind: ScaledObject\nmetadata:\n  name: " + name + "\nspec:\n  scaleTargetRef:\n    name: " + target + "\n"
	if min != "" {
		s += "  minReplicaCount: " + min + "\n"
	}
	if max != "" {
		s += "  maxReplicaCount: " + max + "\n"
	}
	return s + "  triggers:\n    - type: cron\n      metadata: {timezone: UTC, start: 0 8 * * *, end: 0 18 * * *, desiredReplicas: \"5\"}\n"
}

func docs(d ...string) string { return strings.Join(d, "---\n") }

type out struct {
	code           int
	stdout, stderr string
	rep            report
}

// runFiles writes the named files to a temporary directory and runs
// scaleclash there with the arguments, after replacing each file name with
// its path.
func runFiles(t *testing.T, files map[string]string, args ...string) out {
	t.Helper()
	dir := t.TempDir()
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var full []string
	for _, a := range args {
		if _, ok := files[a]; ok {
			a = filepath.Join(dir, a)
		}
		full = append(full, a)
	}
	var so, se bytes.Buffer
	code := run(full, strings.NewReader(""), &so, &se)
	o := out{code: code, stdout: so.String(), stderr: se.String()}
	for _, a := range full {
		if a == "-json" && code != 3 && code != 2 {
			if err := json.Unmarshal(so.Bytes(), &o.rep); err != nil {
				t.Fatalf("bad JSON: %v\n%s", err, so.String())
			}
		}
	}
	return o
}

func kinds(r report) []string {
	var k []string
	for _, f := range r.Findings {
		k = append(k, f.Kind+" "+f.Workload)
	}
	return k
}

func TestPinnedBelowMin(t *testing.T) {
	o := runFiles(t, map[string]string{"a.yaml": docs(deployment("api", "", "3"), hpa("api", "", "api", "5", "20"))}, "-json", "-fail", "a.yaml")
	if o.code != 1 {
		t.Fatalf("exit %d, want 1: %s", o.code, o.stderr)
	}
	if got := kinds(o.rep); len(got) != 1 || got[0] != "PINNED Deployment/api" {
		t.Fatalf("findings %v", got)
	}
	f := o.rep.Findings[0]
	if f.Line != 6 || f.Min != 5 || f.Max != 20 || *f.Replicas != 3 {
		t.Errorf("finding %+v", f)
	}
	if !strings.Contains(f.Message, "below the autoscaler's minimum") {
		t.Errorf("message %q", f.Message)
	}
}

func TestPinnedWithoutFailExitsZero(t *testing.T) {
	o := runFiles(t, map[string]string{"a.yaml": docs(deployment("api", "", "3"), hpa("api", "", "api", "5", "20"))}, "a.yaml")
	if o.code != 0 || !strings.Contains(o.stdout, "PINNED") {
		t.Fatalf("exit %d\n%s%s", o.code, o.stdout, o.stderr)
	}
}

func TestPinnedAboveMaxAndInside(t *testing.T) {
	o := runFiles(t, map[string]string{"a.yaml": docs(
		deployment("big", "", "30"), hpa("big", "", "big", "2", "10"),
		deployment("mid", "", "4"), hpa("mid", "", "mid", "", "10"),
	)}, "-json", "a.yaml")
	if len(o.rep.Findings) != 2 {
		t.Fatalf("findings %v", kinds(o.rep))
	}
	if !strings.Contains(o.rep.Findings[0].Message, "above the autoscaler's maximum") {
		t.Errorf("big: %s", o.rep.Findings[0].Message)
	}
	if !strings.Contains(o.rep.Findings[1].Message, "whatever the autoscaler chose") || o.rep.Findings[1].Min != 1 {
		t.Errorf("mid: %+v", o.rep.Findings[1])
	}
}

func TestQuietCases(t *testing.T) {
	o := runFiles(t, map[string]string{"a.yaml": docs(
		deployment("free", "", ""), hpa("free", "", "free", "2", "10"),
		// min = max = replicas: the autoscaler never changes the count.
		deployment("fixed", "", "3"), hpa("fixed", "", "fixed", "3", "3"),
		// A Deployment no autoscaler scales may set replicas.
		deployment("plain", "", "2"),
	)}, "-json", "-fail", "a.yaml")
	if o.code != 0 || len(o.rep.Findings) != 0 {
		t.Fatalf("exit %d, findings %v\n%s", o.code, kinds(o.rep), o.stderr)
	}
	if o.rep.Stats.Workloads != 2 || o.rep.Stats.HPAs != 2 {
		t.Errorf("stats %+v", o.rep.Stats)
	}
}

func TestScaledObjectDefaults(t *testing.T) {
	o := runFiles(t, map[string]string{"a.yaml": docs(deployment("w", "", "1"), scaledObject("w-so", "w", "", ""))}, "-json", "a.yaml")
	if len(o.rep.Findings) != 1 || o.rep.Findings[0].Min != 0 || o.rep.Findings[0].Max != 100 || o.rep.Findings[0].Autoscaler != "ScaledObject w-so" {
		t.Fatalf("%+v", o.rep.Findings)
	}
}

func TestNamespaces(t *testing.T) {
	files := map[string]string{"a.yaml": docs(
		deployment("api", "shop", "3"), hpa("api", "", "api", "5", "20"),
	)}
	// The HPA has no namespace, so with the default "default" it doesn't
	// match the Deployment in shop.
	o := runFiles(t, files, "a.yaml")
	if o.code != 3 || !strings.Contains(o.stderr, "isn't in the input") {
		t.Fatalf("exit %d\n%s", o.code, o.stderr)
	}
	o = runFiles(t, files, "-n", "shop", "-json", "a.yaml")
	if o.code != 0 || len(o.rep.Findings) != 1 || o.rep.Findings[0].Namespace != "shop" {
		t.Fatalf("exit %d %v\n%s", o.code, kinds(o.rep), o.stderr)
	}
}

func TestOtherKinds(t *testing.T) {
	sts := strings.Replace(deployment("db", "", "2"), "kind: Deployment", "kind: StatefulSet", 1)
	ext := strings.Replace(deployment("old", "", "2"), "apps/v1", "extensions/v1beta1", 1)
	rollout := "apiVersion: argoproj.io/v1alpha1\nkind: Rollout\nmetadata:\n  name: r\nspec:\n  replicas: 4\n  workloadRef:\n    apiVersion: apps/v1\n    kind: Deployment\n    name: base\n"
	rhpa := "apiVersion: autoscaling/v1\nkind: HorizontalPodAutoscaler\nmetadata:\n  name: r\nspec:\n  scaleTargetRef:\n    apiVersion: argoproj.io/v1alpha1\n    kind: Rollout\n    name: r\n  minReplicas: 2\n  maxReplicas: 9\n"
	shpa := strings.Replace(hpa("db", "", "db", "1", "4"), "kind: Deployment", "kind: StatefulSet", 1)
	crd := "apiVersion: autoscaling/v2\nkind: HorizontalPodAutoscaler\nmetadata:\n  name: c\nspec:\n  scaleTargetRef:\n    apiVersion: example.com/v1\n    kind: Widget\n    name: c\n  maxReplicas: 3\n"
	o := runFiles(t, map[string]string{"a.yaml": docs(sts, shpa, ext, hpa("old", "", "old", "1", "5"), rollout, rhpa, crd)}, "-json", "a.yaml")
	got := strings.Join(kinds(o.rep), ",")
	if got != "PINNED StatefulSet/db,PINNED Deployment/old,PINNED Rollout/r" {
		t.Fatalf("findings %s\n%s", got, o.stderr)
	}
	if len(o.rep.Notes) != 1 || !strings.Contains(o.rep.Notes[0], "Widget c, a kind scaleclash doesn't read") {
		t.Errorf("notes %q", o.rep.Notes)
	}
}

func TestGroupMismatchIsNotATarget(t *testing.T) {
	// An HPA for a custom resource named like a Deployment doesn't scale it.
	h := strings.Replace(hpa("api", "", "api", "1", "5"), "apiVersion: apps/v1\n    kind: Deployment", "apiVersion: example.com/v1\n    kind: Deployment", 1)
	o := runFiles(t, map[string]string{"a.yaml": docs(deployment("api", "", "3"), h)}, "a.yaml")
	if o.code != 3 {
		t.Fatalf("exit %d\n%s%s", o.code, o.stdout, o.stderr)
	}
}

func TestTwoAutoscalersNote(t *testing.T) {
	o := runFiles(t, map[string]string{"a.yaml": docs(deployment("api", "", "3"), hpa("api", "", "api", "2", "6"), scaledObject("api-so", "api", "1", "8"))}, "-json", "a.yaml")
	if len(o.rep.Findings) != 2 || len(o.rep.Notes) != 1 || !strings.Contains(o.rep.Notes[0], "scaled by 2 autoscalers") {
		t.Fatalf("%v %q", kinds(o.rep), o.rep.Notes)
	}
}

func TestMissingTargetIsANote(t *testing.T) {
	o := runFiles(t, map[string]string{"a.yaml": docs(deployment("api", "", ""), hpa("api", "", "api", "2", "6"), hpa("gone", "", "gone", "2", "6"))}, "-json", "-fail", "a.yaml")
	if o.code != 0 || len(o.rep.Notes) != 1 || !strings.Contains(o.rep.Notes[0], "Deployment gone in namespace default, which isn't in the input") {
		t.Fatalf("exit %d notes %q", o.code, o.rep.Notes)
	}
}

func TestRemoved(t *testing.T) {
	files := map[string]string{
		"old.yaml": docs(deployment("api", "", "3"), deployment("web", "", "2")),
		"new.yaml": docs(deployment("api", "", ""), hpa("api", "", "api", "5", "20"), deployment("web", "", ""), deployment("new", "", ""), hpa("new", "", "new", "1", "3")),
	}
	o := runFiles(t, files, "-json", "-fail", "-before", "old.yaml", "new.yaml")
	if o.code != 1 || strings.Join(kinds(o.rep), ",") != "REMOVED Deployment/api" {
		t.Fatalf("exit %d %v\n%s", o.code, kinds(o.rep), o.stderr)
	}
	if !strings.Contains(o.rep.Findings[0].Message, "it was 3 at") || len(o.rep.Notes) != 1 || !strings.Contains(o.rep.Notes[0], "Deployment new isn't in the -before files") {
		t.Errorf("%+v %q", o.rep.Findings[0], o.rep.Notes)
	}
	// Without -before nothing is reported.
	o = runFiles(t, files, "-fail", "new.yaml")
	if o.code != 0 {
		t.Fatalf("exit %d", o.code)
	}
}

func TestBeforeWithNoSharedWorkload(t *testing.T) {
	files := map[string]string{
		"old.yaml": deployment("other", "", "3"),
		"new.yaml": docs(deployment("api", "", ""), hpa("api", "", "api", "5", "20")),
	}
	o := runFiles(t, files, "-fail", "-before", "old.yaml", "new.yaml")
	if o.code != 3 || !strings.Contains(o.stderr, "nothing was compared") || o.stdout != "" {
		t.Fatalf("exit %d\n%s%s", o.code, o.stdout, o.stderr)
	}
}

func TestUntrusted(t *testing.T) {
	good := docs(deployment("api", "", "3"), hpa("api", "", "api", "5", "20"))
	cases := map[string]string{
		"empty":            "",
		"blank":            "\n\n",
		"no newline":       strings.TrimSuffix(good, "\n"),
		"garbage":          "\x00\x01\x02\xff\xfe",
		"text":             "hello there\n",
		"helm error":       "Error: INSTALLATION FAILED: execution error at (web/templates/deployment.yaml:12:4): image.tag is required\n",
		"go build error":   "# example.com/app\n./main.go:12:2: undefined: foo\n",
		"cut at key":       good[:strings.Index(good, "  maxReplicas")] + "  scaleTargetRef:\n",
		"no maxReplicas":   good[:strings.Index(good, "  maxReplicas")],
		"no target name":   strings.Replace(good, "    name: api\n  minReplicas", "  minReplicas", 1),
		"no containers":    good[:strings.Index(good, "      containers:")] + "---\n" + hpa("api", "", "api", "5", "20"),
		"no image":         strings.Replace(good, "          image: example.com/app:1\n", "", 1),
		"string replicas":  strings.Replace(good, "replicas: 3", "replicas: \"3\"", 1),
		"no autoscaler":    deployment("api", "", "3"),
		"live object":      strings.Replace(good, "  name: api\n", "  name: api\n  uid: 1b2c\n", 1),
		"duplicate":        docs(good, deployment("api", "", "4")),
		"template":         strings.Replace(good, "replicas: 3", "replicas: {{ .Values.replicaCount }}", 1),
		"kustomization":    "apiVersion: kustomize.config.k8s.io/v1beta1\nkind: Kustomization\nresources: [a.yaml]\n",
		"so no triggers":   docs(deployment("w", "", "1"), strings.Split(scaledObject("w", "w", "", ""), "  triggers:")[0]),
		"negative max":     strings.Replace(good, "maxReplicas: 20", "maxReplicas: -2", 1),
		"html":             "<!DOCTYPE html>\n<html><body>502 Bad Gateway</body></html>\n",
		"json cut":         `{"apiVersion": "v1", "kind": "List", "items": [` + "\n",
		"not k8s":          "name: x\nvalues: [1, 2]\n",
		"workload no spec": docs("apiVersion: apps/v1\nkind: Deployment\nmetadata:\n  name: api\n", hpa("api", "", "api", "5", "20")),
	}
	for name, data := range cases {
		for _, fail := range []bool{false, true} {
			args := []string{"a.yaml"}
			if fail {
				args = []string{"-fail", "a.yaml"}
			}
			o := runFiles(t, map[string]string{"a.yaml": data}, args...)
			if o.code != 3 || o.stdout != "" || !strings.Contains(o.stderr, "No result") {
				t.Errorf("%s (fail=%v): exit %d, want 3 and no result\nstdout: %s\nstderr: %s", name, fail, o.code, o.stdout, o.stderr)
			}
			// The same file as -before, with real current manifests.
			// Old manifests don't need an autoscaler.
			if name == "no autoscaler" {
				continue
			}
			o = runFiles(t, map[string]string{"b.yaml": data, "cur.yaml": good}, append(append([]string{"-before", "b.yaml"}, args[:len(args)-1]...), "cur.yaml")...)
			if o.code != 3 || o.stdout != "" {
				t.Errorf("-before %s (fail=%v): exit %d, want 3\nstdout: %s\nstderr: %s", name, fail, o.code, o.stdout, o.stderr)
			}
		}
	}
}

func TestListAndJSONAndStdin(t *testing.T) {
	list := `{"apiVersion": "v1", "kind": "List", "items": [
  {"apiVersion": "apps/v1", "kind": "Deployment", "metadata": {"name": "api"}, "spec": {"replicas": 2, "selector": {"matchLabels": {"app": "api"}}, "template": {"metadata": {"labels": {"app": "api"}}, "spec": {"containers": [{"name": "a", "image": "x:1"}]}}}},
  {"apiVersion": "autoscaling/v2", "kind": "HorizontalPodAutoscaler", "metadata": {"name": "api"}, "spec": {"scaleTargetRef": {"apiVersion": "apps/v1", "kind": "Deployment", "name": "api"}, "minReplicas": 1, "maxReplicas": 4}}
]}
`
	var so, se bytes.Buffer
	code := run([]string{"-fail", "-"}, strings.NewReader(list), &so, &se)
	if code != 1 || !strings.Contains(so.String(), "PINNED  stdin:2  Deployment/api") {
		t.Fatalf("exit %d\n%s%s", code, so.String(), se.String())
	}
	so.Reset()
	se.Reset()
	code = run([]string{"-before", "-", "-"}, strings.NewReader(list), &so, &se)
	if code != 2 {
		t.Fatalf("stdin twice: exit %d", code)
	}
}

func TestUsage(t *testing.T) {
	var so, se bytes.Buffer
	if code := run(nil, strings.NewReader(""), &so, &se); code != 2 {
		t.Errorf("no args: exit %d", code)
	}
	if code := run([]string{"-nope", "x"}, strings.NewReader(""), &so, &se); code != 2 {
		t.Errorf("bad flag: exit %d", code)
	}
	if code := run([]string{"/does/not/exist"}, strings.NewReader(""), &so, &se); code != 3 {
		t.Errorf("missing path: exit %d", code)
	}
	so.Reset()
	if code := run([]string{"-version"}, strings.NewReader(""), &so, &se); code != 0 || so.String() != "scaleclash "+version+"\n" {
		t.Errorf("version: %d %q", code, so.String())
	}
}

func TestWrap(t *testing.T) {
	got := wrap("aaa bbb ccc", 7, "  ")
	if got != "  aaa\n  bbb\n  ccc" {
		t.Errorf("%q", got)
	}
}

func TestGitHubAnnotations(t *testing.T) {
	var output bytes.Buffer
	writeGitHub(&output, &report{Findings: []finding{
		{Kind: kindPinned, File: "a,b:c%25\r\n.yaml", Line: 6, Message: "pinned %\r\n::error::no"},
		{Kind: kindRemoved, File: "new.yaml", Line: 1, Message: "removed"},
	}})
	want := "::warning file=a%2Cb%3Ac%2525%0D%0A.yaml,line=6::PINNED pinned %25%0D%0A::error::no\n" +
		"::warning file=new.yaml,line=1::REMOVED removed\n"
	if output.String() != want {
		t.Fatalf("want %q, got %q", want, output.String())
	}
}

func TestGitHubFormatCLI(t *testing.T) {
	current := docs(deployment("api", "", "3"), hpa("api", "", "api", "5", "20"), deployment("web", "", ""), hpa("web", "", "web", "2", "5"))
	previous := docs(deployment("api", "", "3"), deployment("web", "", "3"))
	dir := t.TempDir()
	newPath, oldPath := filepath.Join(dir, "new.yaml"), filepath.Join(dir, "old.yaml")
	for path, text := range map[string]string{newPath: current, oldPath: previous} {
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, fail := range []bool{false, true} {
		var args []string
		if fail {
			args = append(args, "-fail")
		}
		var jsonOut, annotations, stderr bytes.Buffer
		jsonCode := run(append(append([]string{"-json"}, args...), "-before", oldPath, newPath), strings.NewReader(""), &jsonOut, &stderr)
		var r report
		if err := json.Unmarshal(jsonOut.Bytes(), &r); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(kinds(r), ","); got != "PINNED Deployment/api,REMOVED Deployment/web" {
			t.Fatalf("unexpected findings: %s", got)
		}
		code := run(append(append([]string{"-format", "github"}, args...), "-before", oldPath, newPath), strings.NewReader(""), &annotations, &stderr)
		want := fmt.Sprintf("::warning file=%s,line=%d::PINNED %s\n::warning file=%s,line=%d::REMOVED %s\n", newPath, r.Findings[0].Line, r.Findings[0].Message, newPath, r.Findings[1].Line, r.Findings[1].Message)
		if code != jsonCode || annotations.String() != want {
			t.Fatalf("code %d (JSON %d), want %q, got %q", code, jsonCode, want, annotations.String())
		}
	}
	clean := docs(deployment("api", "", ""), hpa("api", "", "api", "5", "20"))
	o := runFiles(t, map[string]string{"a.yaml": clean}, "-format", "github", "-fail", "a.yaml")
	if o.code != 0 || o.stdout != "" {
		t.Fatalf("clean result: %+v", o)
	}
	for _, bad := range []string{"", "garbage\n", "apiVersion: apps/v1", "Error: helm template failed\n"} {
		for _, before := range []bool{false, true} {
			args := []string{"-format", "github", "-fail", "bad.yaml"}
			if before {
				args = []string{"-format", "github", "-fail", "-before", "bad.yaml", "good.yaml"}
			}
			o := runFiles(t, map[string]string{"bad.yaml": bad, "good.yaml": current}, args...)
			if o.code != 3 || o.stdout != "" {
				t.Errorf("before=%t, input=%q: exit %d, output %q", before, bad, o.code, o.stdout)
			}
		}
	}
	for _, args := range [][]string{{"-format", "unknown", "a.yaml"}, {"-format", "github", "-json", "a.yaml"}} {
		o := runFiles(t, map[string]string{"a.yaml": current}, args...)
		if o.code != 2 || o.stdout != "" {
			t.Errorf("bad format: %+v", o)
		}
	}
}
