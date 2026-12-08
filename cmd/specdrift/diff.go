package main

import (
	"fmt"
	"io"

	"github.com/betulaydurmuss/specdrift/internal/diff"
	"github.com/betulaydurmuss/specdrift/internal/report"
	"github.com/betulaydurmuss/specdrift/internal/spec"
)

func init() {
	register(command{"diff", "compare two versions and classify every change", diffCmd})
	register(command{"check", "list problems in a description", checkCmd})
}

func diffCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("diff", stderr, "old new")
	format := fs.String("format", "text", "output format: text, markdown or json")
	min := fs.String("min", "info", "least serious level to show: breaking, warning or info")
	failOn := fs.String("fail-on", "breaking", "exit 1 when a change is at least this serious: breaking, warning or never")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 2 {
		fs.Usage()
		return errUsage
	}
	if err := level(*min, false); err != nil {
		return err
	}
	if err := level(*failOn, true); err != nil {
		return err
	}
	a, err := spec.Load(fs.Arg(0))
	if err != nil {
		return err
	}
	b, err := spec.Load(fs.Arg(1))
	if err != nil {
		return err
	}
	r := diff.Compare(a, b)
	if err := report.Diff(stdout, r, report.Options{Format: *format, Min: *min}); err != nil {
		return err
	}
	switch *failOn {
	case diff.Breaking:
		if r.Count(diff.Breaking) > 0 {
			return errFailed
		}
	case diff.Warning:
		if r.Count(diff.Breaking)+r.Count(diff.Warning) > 0 {
			return errFailed
		}
	}
	return nil
}

func level(v string, never bool) error {
	switch v {
	case diff.Breaking, diff.Warning, diff.Info:
		return nil
	case "never":
		if never {
			return nil
		}
	}
	return fmt.Errorf("level %q: want breaking, warning or info", v)
}

func checkCmd(args []string, stdout, stderr io.Writer) error {
	fs := newFlags("check", stderr, "file")
	format := fs.String("format", "text", "output format: text, markdown or json")
	min := fs.String("min", "info", "least serious problem to show: error, warning or info")
	strict := fs.Bool("strict", false, "exit 1 on warnings as well as errors")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		fs.Usage()
		return errUsage
	}
	switch *min {
	case spec.Error, spec.Warning, spec.Info:
	default:
		return fmt.Errorf("level %q: want error, warning or info", *min)
	}
	s, err := spec.Load(fs.Arg(0))
	if err != nil {
		return err
	}
	if err := report.Check(stdout, s, report.Options{Format: *format, Min: *min}); err != nil {
		return err
	}
	if s.Count(spec.Error) > 0 || *strict && s.Count(spec.Warning) > 0 {
		return errFailed
	}
	return nil
}
