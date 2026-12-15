package main

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// workloadKinds are the kinds whose replica count is spec.replicas and
// that scaleclash checks. The value is the API group they belong to.
var workloadKinds = map[string]string{
	"Deployment":            "apps",
	"StatefulSet":           "apps",
	"ReplicaSet":            "apps",
	"ReplicationController": "",
	"Rollout":               "argoproj.io",
}

// autoscaler is a HorizontalPodAutoscaler or a KEDA ScaledObject.
type autoscaler struct {
	obj       *object
	min, max  int
	minSet    bool
	maxSet    bool
	targetAPI string // apiVersion in scaleTargetRef, may be ""
	target    objKey
}

func (a *autoscaler) label() string {
	return a.obj.kind + " " + a.obj.name
}

func (a *autoscaler) where() string {
	return fmt.Sprintf("%s:%d", a.obj.file, a.obj.line)
}

// objKey names an object by kind, namespace and name.
type objKey struct {
	kind, namespace, name string
}

// Finding kinds.
const (
	kindPinned  = "PINNED"
	kindRemoved = "REMOVED"
)

type finding struct {
	Kind       string   `json:"kind"`
	File       string   `json:"file"`
	Line       int      `json:"line"`
	Workload   string   `json:"workload"`
	Namespace  string   `json:"namespace"`
	Replicas   *int     `json:"replicas,omitempty"`
	Autoscaler string   `json:"autoscaler"`
	Min        int      `json:"minReplicas"`
	Max        int      `json:"maxReplicas"`
	Message    string   `json:"message"`
	Evidence   []string `json:"evidence"`
}

type stats struct {
	Files       int `json:"files"`
	Objects     int `json:"objects"`
	HPAs        int `json:"horizontalPodAutoscalers"`
	ScaledObjs  int `json:"scaledObjects"`
	Workloads   int `json:"workloadsScaled"`
	BeforeFiles int `json:"beforeFiles,omitempty"`
}

type report struct {
	Version  string    `json:"version"`
	Stats    stats     `json:"stats"`
	Findings []finding `json:"findings"`
	Notes    []string  `json:"notes"`
}

// intField reads an integer field. A missing or null field returns ok
// false and no error. Anything else that isn't a whole number is an error,
// because the API server would reject it.
func intField(v *val, what string) (n int, ok bool, err error) {
	if v == nil || v.kind == vNull {
		return 0, false, nil
	}
	if v.kind != vNumber {
		return 0, false, fmt.Errorf("%s is %s, not a number", what, kindName(v))
	}
	n, err = strconv.Atoi(v.s)
	if err != nil || n < 0 {
		return 0, false, fmt.Errorf("%s is %q, not a whole number of replicas", what, v.s)
	}
	return n, true, nil
}

func groupOf(apiVersion string) string {
	if i := strings.IndexByte(apiVersion, '/'); i >= 0 {
		return apiVersion[:i]
	}
	return ""
}

// readAutoscaler reads an HPA or ScaledObject. The second result is false
// for objects that are neither.
func readAutoscaler(o *object, defNS string) (*autoscaler, bool, error) {
	group := groupOf(o.apiVersion)
	isHPA := o.kind == "HorizontalPodAutoscaler" && group == "autoscaling"
	isSO := o.kind == "ScaledObject" && group == "keda.sh"
	if !isHPA && !isSO {
		return nil, false, nil
	}
	where := fmt.Sprintf("%s:%d: %s %s", o.file, o.line, o.kind, o.name)
	spec := o.v.get("spec")
	if spec == nil || spec.kind != vMap {
		return nil, true, untrusted("%s has no spec, so the file may be cut off", where)
	}
	ref := spec.get("scaleTargetRef")
	if ref == nil || ref.kind != vMap {
		return nil, true, untrusted("%s has no spec.scaleTargetRef, so the file may be cut off", where)
	}
	name, _ := ref.get("name").str()
	if name == "" {
		return nil, true, untrusted("%s has no spec.scaleTargetRef.name, so the file may be cut off", where)
	}
	kind, _ := ref.get("kind").str()
	api, _ := ref.get("apiVersion").str()
	if isSO {
		tr := spec.get("triggers")
		if tr == nil || tr.kind != vSeq || len(tr.items) == 0 {
			return nil, true, untrusted("%s has no spec.triggers, which KEDA requires, so the file may be cut off", where)
		}
		for i, t := range tr.items {
			if typ, _ := t.get("type").str(); typ == "" {
				return nil, true, untrusted("%s: trigger %d has no type, which KEDA requires, so the file may be cut off", where, i+1)
			}
		}
	}
	a := &autoscaler{obj: o, targetAPI: api}
	minKey, maxKey := "minReplicas", "maxReplicas"
	if isSO {
		minKey, maxKey = "minReplicaCount", "maxReplicaCount"
		// KEDA's defaults: Deployment in apps/v1, 0 to 100 replicas.
		if kind == "" {
			kind = "Deployment"
		}
		if api == "" {
			a.targetAPI = "apps/v1"
		}
		a.min, a.max = 0, 100
	} else {
		if kind == "" {
			return nil, true, untrusted("%s has no spec.scaleTargetRef.kind, so the file may be cut off", where)
		}
		a.min = 1
	}
	var err error
	var ok bool
	var n int
	if n, ok, err = intField(spec.get(minKey), "spec."+minKey); err != nil {
		return nil, true, untrusted("%s: %v", where, err)
	} else if ok {
		a.min, a.minSet = n, true
	}
	if n, ok, err = intField(spec.get(maxKey), "spec."+maxKey); err != nil {
		return nil, true, untrusted("%s: %v", where, err)
	} else if ok {
		a.max, a.maxSet = n, true
	} else if isHPA {
		return nil, true, untrusted("%s has no spec.maxReplicas, which the API requires, so the file may be cut off", where)
	}
	a.target = objKey{kind: kind, namespace: o.ns(defNS), name: name}
	return a, true, nil
}

// matches reports whether a workload object is the autoscaler's target.
func (a *autoscaler) matches(o *object, defNS string) bool {
	if o.kind != a.target.kind || o.name != a.target.name || o.ns(defNS) != a.target.namespace {
		return false
	}
	if a.targetAPI == "" {
		return true
	}
	g1, g2 := groupOf(a.targetAPI), groupOf(o.apiVersion)
	if g1 == g2 {
		return true
	}
	// Deployments and ReplicaSets moved from extensions to apps.
	legacy := func(g string) bool { return g == "apps" || g == "extensions" }
	return legacy(g1) && legacy(g2)
}

// workloadReplicas checks a workload the way the API server would need it
// and returns its spec.replicas, if set.
func workloadReplicas(o *object) (n int, set bool, line int, err error) {
	where := fmt.Sprintf("%s:%d: %s %s", o.file, o.line, o.kind, o.name)
	spec := o.v.get("spec")
	if spec == nil || spec.kind != vMap {
		return 0, false, 0, untrusted("%s has no spec, so the file may be cut off", where)
	}
	if o.kind != "Rollout" && o.kind != "ReplicationController" {
		if spec.get("selector") == nil || spec.get("template") == nil {
			return 0, false, 0, untrusted("%s has no spec.selector or spec.template, which the API requires, so the file may be cut off", where)
		}
	}
	// A pod template needs containers with a name and an image. Checking
	// them catches most files cut off inside a workload.
	if tpl := spec.get("template"); tpl != nil {
		cs := tpl.path("spec", "containers")
		if cs == nil || cs.kind != vSeq || len(cs.items) == 0 {
			return 0, false, 0, untrusted("%s has no containers in spec.template.spec, which the API requires, so the file may be cut off", where)
		}
		for i, c := range cs.items {
			name, _ := c.get("name").str()
			image, _ := c.get("image").str()
			if name == "" || image == "" {
				return 0, false, 0, untrusted("%s: container %d in spec.template.spec has no name or image, which the API requires, so the file may be cut off", where, i+1)
			}
		}
	}
	r := spec.get("replicas")
	n, set, err = intField(r, "spec.replicas")
	if err != nil {
		return 0, false, 0, untrusted("%s: %v", where, err)
	}
	if set {
		line = r.line
	}
	return n, set, line, nil
}

// isLive reports whether an object was read back from a cluster, where
// spec.replicas is always filled in.
func isLive(o *object) bool {
	md := o.v.get("metadata")
	for _, k := range []string{"uid", "resourceVersion", "managedFields", "creationTimestamp"} {
		if v := md.get(k); v != nil && v.kind != vNull {
			return true
		}
	}
	return false
}

type input struct {
	files []string
	objs  []*object
}

func loadInput(paths []string, stdin *stdinOnce) (*input, error) {
	files, err := listFiles(paths)
	if err != nil {
		return nil, err
	}
	in := &input{files: files}
	seen := map[string]string{}
	for _, f := range files {
		r, err := stdin.reader(f)
		if err != nil {
			return nil, err
		}
		objs, err := readFile(f, r)
		if err != nil {
			return nil, err
		}
		for _, o := range objs {
			if isLive(o) {
				return nil, untrusted("%s:%d: %s %s has metadata.uid, resourceVersion, managedFields or creationTimestamp, so it was read from a cluster, where spec.replicas is always set; pass the manifests you apply (helm template, kubectl kustomize or your YAML files)", o.file, o.line, o.kind, o.name)
			}
			id := o.apiVersion + " " + o.kind + " " + o.namespace + "/" + o.name
			if prev, ok := seen[id]; ok {
				return nil, untrusted("%s:%d: %s %s is defined twice (also at %s), so which one is applied depends on the tool", o.file, o.line, o.kind, o.name, prev)
			}
			seen[id] = fmt.Sprintf("%s:%d", o.file, o.line)
		}
		in.objs = append(in.objs, objs...)
	}
	return in, nil
}

type target struct {
	obj      *object
	replicas int
	set      bool
	line     int
	scalers  []*autoscaler
}

// analyze checks the current manifests, and the previous ones if given.
func analyze(cur, before *input, defNS string) (*report, error) {
	r := &report{Version: version, Findings: []finding{}, Notes: []string{}}
	r.Stats.Files = len(cur.files)
	r.Stats.Objects = len(cur.objs)
	// Check every workload, scaled or not, so a file cut off inside one is
	// refused.
	for _, in := range []*input{cur, before} {
		if in == nil {
			continue
		}
		for _, o := range in.objs {
			if g, ok := workloadKinds[o.kind]; ok && groupOf(o.apiVersion) == g || o.kind == "Deployment" && groupOf(o.apiVersion) == "extensions" {
				if _, _, _, err := workloadReplicas(o); err != nil {
					if in == before {
						return nil, untrusted("-before: %s", err.(errUntrusted).msg)
					}
					return nil, err
				}
			}
			if in == before {
				if _, _, err := readAutoscaler(o, defNS); err != nil {
					return nil, untrusted("-before: %s", err.(errUntrusted).msg)
				}
			}
		}
	}
	var scalers []*autoscaler
	for _, o := range cur.objs {
		a, ok, err := readAutoscaler(o, defNS)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if a.obj.kind == "ScaledObject" {
			r.Stats.ScaledObjs++
		} else {
			r.Stats.HPAs++
		}
		scalers = append(scalers, a)
	}
	if len(scalers) == 0 {
		return nil, untrusted("found no HorizontalPodAutoscaler or KEDA ScaledObject in %s, so there is nothing to check; pass the manifests that hold both the workloads and their autoscalers", plural(len(cur.files), "file", "files"))
	}
	var targets []*target
	byObj := map[*object]*target{}
	for _, a := range scalers {
		if _, known := workloadKinds[a.target.kind]; !known {
			r.Notes = append(r.Notes, fmt.Sprintf("%s (%s) scales %s %s, a kind scaleclash doesn't read, so it wasn't checked.", a.label(), a.where(), a.target.kind, a.target.name))
			continue
		}
		var found *object
		for _, o := range cur.objs {
			if a.matches(o, defNS) {
				found = o
				break
			}
		}
		if found == nil {
			r.Notes = append(r.Notes, fmt.Sprintf("%s (%s) scales %s %s in namespace %s, which isn't in the input, so it wasn't checked.", a.label(), a.where(), a.target.kind, a.target.name, a.target.namespace))
			continue
		}
		t := byObj[found]
		if t == nil {
			n, set, line, err := workloadReplicas(found)
			if err != nil {
				return nil, err
			}
			t = &target{obj: found, replicas: n, set: set, line: line}
			byObj[found] = t
			targets = append(targets, t)
		}
		t.scalers = append(t.scalers, a)
	}
	if len(targets) == 0 {
		return nil, untrusted("none of the %s scale a workload in the input, so nothing was checked:\n  %s", plural(len(scalers), "autoscaler", "autoscalers"), strings.Join(r.Notes, "\n  "))
	}
	r.Stats.Workloads = len(targets)
	for _, t := range targets {
		if len(t.scalers) > 1 {
			var names []string
			for _, a := range t.scalers {
				names = append(names, fmt.Sprintf("%s (%s)", a.label(), a.where()))
			}
			r.Notes = append(r.Notes, fmt.Sprintf("%s %s is scaled by %d autoscalers: %s. They will fight each other; scaleclash checks it against each.", t.obj.kind, t.obj.name, len(t.scalers), strings.Join(names, ", ")))
		}
		if t.set {
			for _, a := range t.scalers {
				if f, ok := pinned(t, a, defNS); ok {
					r.Findings = append(r.Findings, f)
				}
			}
		}
	}
	if before != nil {
		r.Stats.BeforeFiles = len(before.files)
		compared := 0
		for _, t := range targets {
			var prev *object
			for _, o := range before.objs {
				if o.kind == t.obj.kind && o.name == t.obj.name && o.ns(defNS) == t.obj.ns(defNS) {
					prev = o
					break
				}
			}
			if prev == nil {
				r.Notes = append(r.Notes, fmt.Sprintf("%s %s isn't in the -before files, so it is new and wasn't compared.", t.obj.kind, t.obj.name))
				continue
			}
			compared++
			pn, pset, pline, err := workloadReplicas(prev)
			if err != nil {
				return nil, err
			}
			if pset && !t.set {
				r.Findings = append(r.Findings, removed(t, prev, pn, pline, defNS))
			}
		}
		if compared == 0 {
			return nil, untrusted("the -before files (%s) have none of the %s the autoscalers scale, so nothing was compared; pass the manifests as they were last applied", strings.Join(before.files, ", "), plural(len(targets), "workload", "workloads"))
		}
	}
	sort.SliceStable(r.Findings, func(i, j int) bool {
		if r.Findings[i].File != r.Findings[j].File {
			return r.Findings[i].File < r.Findings[j].File
		}
		return r.Findings[i].Line < r.Findings[j].Line
	})
	return r, nil
}

func rangeText(a *autoscaler) string {
	return fmt.Sprintf("%d to %d replicas", a.min, a.max)
}

func pinned(t *target, a *autoscaler, defNS string) (finding, bool) {
	o := t.obj
	n := t.replicas
	// An autoscaler whose range is exactly this count never changes it.
	if a.min == a.max && a.min == n {
		return finding{}, false
	}
	var effect string
	switch {
	case n < a.min:
		effect = fmt.Sprintf("Every kubectl apply or Helm 3 upgrade sets it back to %d, below the autoscaler's minimum, and removes the pods above %d until the autoscaler scales up again.", n, n)
	case n > a.max:
		effect = fmt.Sprintf("Every kubectl apply or Helm 3 upgrade sets it back to %d, above the autoscaler's maximum, until the autoscaler scales down again.", n)
	default:
		effect = fmt.Sprintf("Every kubectl apply or Helm 3 upgrade sets it back to %d, whatever the autoscaler chose, so a deploy at peak load removes pods until the autoscaler scales up again.", n)
	}
	msg := fmt.Sprintf("%s %s sets spec.replicas: %d and %s (%s) scales it from %s. %s Server-side apply (kubectl apply --server-side, Helm 4) fails with a conflict on .spec.replicas instead, once the autoscaler has changed the count. Fix: remove spec.replicas (in a chart, render it only when autoscaling is off). The first client-side apply or Helm 3 upgrade without it drops the workload to 1 replica, unless you run kubectl apply set-last-applied first.",
		o.kind, o.name, n, a.label(), a.where(), rangeText(a), effect)
	nn := n
	return finding{
		Kind: kindPinned, File: o.file, Line: t.line, Workload: o.kind + "/" + o.name, Namespace: o.ns(defNS),
		Replicas: &nn, Autoscaler: a.label(), Min: a.min, Max: a.max, Message: msg,
		Evidence: []string{fmt.Sprintf("spec.replicas: %d at %s:%d", n, o.file, t.line), fmt.Sprintf("%s targets %s %s at %s", a.label(), a.target.kind, a.target.name, a.where())},
	}, true
}

func removed(t *target, prev *object, pn, pline int, defNS string) finding {
	o := t.obj
	a := t.scalers[0]
	msg := fmt.Sprintf("%s %s no longer sets spec.replicas (it was %d at %s:%d), and %s (%s) scales it from %s. kubectl apply (client-side) and Helm 3 delete the field on the next apply, so the API server sets it to 1 and every pod but one is removed until the autoscaler scales up again. Server-side apply and Helm 4 keep the current count once the autoscaler has changed it. Fix: with kubectl, run kubectl apply set-last-applied -f with the new manifest before applying it; with Helm 3, there is no such step, so roll it out when load is low.",
		o.kind, o.name, pn, prev.file, pline, a.label(), a.where(), rangeText(a))
	return finding{
		Kind: kindRemoved, File: o.file, Line: o.line, Workload: o.kind + "/" + o.name, Namespace: o.ns(defNS),
		Autoscaler: a.label(), Min: a.min, Max: a.max, Message: msg,
		Evidence: []string{fmt.Sprintf("spec.replicas: %d at %s:%d before", pn, prev.file, pline), fmt.Sprintf("no spec.replicas in %s %s at %s:%d now", o.kind, o.name, o.file, o.line)},
	}
}

func plural(n int, one, many string) string {
	if n == 1 {
		return fmt.Sprintf("%d %s", n, one)
	}
	return fmt.Sprintf("%d %s", n, many)
}
