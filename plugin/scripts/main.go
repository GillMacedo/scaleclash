// Command scaleclash reads rendered Kubernetes manifests and reports
// Deployments, StatefulSets, ReplicaSets and Argo Rollouts that set
// spec.replicas while a HorizontalPodAutoscaler or KEDA ScaledObject scales
// them, so every apply resets the count. With -before it also reports
// workloads whose spec.replicas was just removed, which drops them to one
// replica on the next client-side apply or Helm 3 upgrade.
//
// It reads files only. Exit codes: 0 done, 1 findings with -fail, 2 bad
// usage, 3 input that can't be trusted.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
)

const version = "0.1.0"

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

type listFlag []string

func (l *listFlag) String() string     { return strings.Join(*l, ",") }
func (l *listFlag) Set(s string) error { *l = append(*l, s); return nil }

// stdinOnce hands out stdin to the first "-" argument only.
type stdinOnce struct {
	r    io.Reader
	used bool
}

func (s *stdinOnce) reader(path string) (io.Reader, error) {
	if path != "-" {
		return nil, nil
	}
	if s.used {
		return nil, errors.New("stdin (-) can be given only once")
	}
	s.used = true
	return s.r, nil
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("scaleclash", flag.ContinueOnError)
	fs.SetOutput(stderr)
	fail := fs.Bool("fail", false, "exit 1 when there are findings")
	asJSON := fs.Bool("json", false, "print JSON")
	format := fs.String("format", "text", "output format: text or github")
	ns := fs.String("n", "default", "namespace of objects that don't set one (what kubectl apply -n would use)")
	var before listFlag
	fs.Var(&before, "before", "manifests as they were last applied, to find a removed spec.replicas (file or directory, repeatable)")
	showVersion := fs.Bool("version", false, "print the version and exit")
	fs.Usage = func() {
		fmt.Fprintf(stderr, "Usage: scaleclash [-fail] [-json | -format github] [-n NAMESPACE] [-before PATH] FILE_OR_DIR... (- for stdin)\n\nReports workloads that set spec.replicas while an autoscaler scales them.\n\n")
		fs.PrintDefaults()
	}
	if err := fs.Parse(args); err != nil {
		if err == flag.ErrHelp {
			return 0
		}
		return 2
	}
	if *showVersion {
		fmt.Fprintln(stdout, "scaleclash", version)
		return 0
	}
	if *format != "text" && *format != "github" {
		fmt.Fprintf(stderr, "scaleclash: unknown output format %q\n", *format)
		return 2
	}
	if *asJSON && *format == "github" {
		fmt.Fprintln(stderr, "scaleclash: -json and -format github cannot be combined")
		return 2
	}
	paths := fs.Args()
	if len(paths) == 0 {
		fmt.Fprintln(stderr, "scaleclash: give the rendered manifests to check: files, directories or - for stdin")
		fs.Usage()
		return 2
	}
	if *ns == "" {
		fmt.Fprintln(stderr, "scaleclash: -n needs a namespace")
		return 2
	}
	in := &stdinOnce{r: stdin}
	r, err := load(paths, before, in, *ns)
	if err != nil {
		var u errUntrusted
		if errors.As(err, &u) {
			fmt.Fprintf(stderr, "scaleclash: can't check %s. No result:\n  %s\n", strings.Join(paths, " "), strings.ReplaceAll(u.msg, "\n", "\n  "))
			return 3
		}
		fmt.Fprintf(stderr, "scaleclash: %v\n", err)
		return 2
	}
	if *asJSON {
		enc := json.NewEncoder(stdout)
		enc.SetIndent("", "  ")
		enc.Encode(r)
	} else if *format == "github" {
		writeGitHub(stdout, r)
	} else {
		writeText(stdout, r)
	}
	if *fail && len(r.Findings) > 0 {
		return 1
	}
	return 0
}

func load(paths, before []string, in *stdinOnce, ns string) (*report, error) {
	cur, err := loadInput(paths, in)
	if err != nil {
		return nil, err
	}
	var prev *input
	if len(before) > 0 {
		prev, err = loadInput(before, in)
		if err != nil {
			var u errUntrusted
			if errors.As(err, &u) {
				return nil, untrusted("-before: %s", u.msg)
			}
			return nil, err
		}
	}
	return analyze(cur, prev, ns)
}

func writeText(w io.Writer, r *report) {
	s := r.Stats
	var parts []string
	if s.HPAs > 0 {
		parts = append(parts, plural(s.HPAs, "HorizontalPodAutoscaler", "HorizontalPodAutoscalers"))
	}
	if s.ScaledObjs > 0 {
		parts = append(parts, plural(s.ScaledObjs, "ScaledObject", "ScaledObjects"))
	}
	head := fmt.Sprintf("scaleclash: read %s and %s. Found %s scaling %s.",
		plural(s.Files, "file", "files"), plural(s.Objects, "object", "objects"), strings.Join(parts, " and "), plural(s.Workloads, "workload", "workloads"))
	if s.BeforeFiles > 0 {
		head += fmt.Sprintf(" Compared with %s from -before.", plural(s.BeforeFiles, "file", "files"))
	}
	if len(r.Findings) == 0 {
		head += " No workload sets a replica count that an autoscaler owns."
	} else {
		head += " " + plural(len(r.Findings), "problem.", "problems.")
	}
	fmt.Fprintln(w, wrap(head, 80, ""))
	for _, f := range r.Findings {
		fmt.Fprintf(w, "\n%s  %s:%d  %s\n", f.Kind, f.File, f.Line, f.Workload)
		fmt.Fprintln(w, wrap(f.Message, 80, "  "))
	}
	for _, n := range r.Notes {
		fmt.Fprintln(w)
		fmt.Fprintln(w, wrap("NOTE  "+n, 80, "  "))
	}
}

// GitHub workflow commands have different escaping rules for the message
// data and command properties. Escape % first to preserve literal escapes.
var githubData = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A")
var githubProperty = strings.NewReplacer("%", "%25", "\r", "%0D", "\n", "%0A", ":", "%3A", ",", "%2C")

func writeGitHub(w io.Writer, r *report) {
	for _, f := range r.Findings {
		fmt.Fprintf(w, "::warning file=%s,line=%d::%s\n", githubProperty.Replace(f.File), f.Line, githubData.Replace(f.Kind+" "+f.Message))
	}
}

// wrap breaks text into lines of at most width characters, indenting each
// line with indent.
func wrap(text string, width int, indent string) string {
	var b strings.Builder
	line := indent
	for _, word := range strings.Fields(text) {
		if len(line) > len(indent) && len(line)+1+len(word) > width {
			b.WriteString(line)
			b.WriteByte('\n')
			line = indent
		}
		if len(line) > len(indent) {
			line += " "
		}
		line += word
	}
	b.WriteString(line)
	return b.String()
}
