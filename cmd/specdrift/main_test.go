package main

import (
	"bytes"
	"strings"
	"testing"
)

const specs = "../../internal/demo/specs/"

func TestUsageAndVersion(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run(nil, &out, &errb); code != 2 || !strings.Contains(errb.String(), "diff") {
		t.Fatalf("usage %d %q", code, errb.String())
	}
	if code := run([]string{"version"}, &out, &errb); code != 0 || !strings.HasPrefix(out.String(), "specdrift ") {
		t.Fatalf("version %q", out.String())
	}
}

func TestDiff(t *testing.T) {
	var out, errb bytes.Buffer
	code := run([]string{"diff", "-format", "markdown", specs + "pantry-1.1.yaml", specs + "pantry-2.0.yaml"}, &out, &errb)
	if code != 1 || !strings.Contains(out.String(), "## Pantry API 1.1 → 2.0") || errb.Len() != 0 {
		t.Fatalf("breaking release should exit 1 quietly: %d %q", code, errb.String())
	}
	out.Reset()
	if code := run([]string{"diff", "-fail-on", "never", specs + "pantry-1.1.yaml", specs + "pantry-2.0.yaml"}, &out, &errb); code != 0 {
		t.Fatal(code)
	}
	if code := run([]string{"diff", specs + "pantry-1.0.yaml", specs + "pantry-1.1.yaml"}, &out, &errb); code != 0 {
		t.Fatal("an additive release passes by default")
	}
	if code := run([]string{"diff", "-fail-on", "warning", specs + "pantry-1.0.yaml", specs + "pantry-1.1.yaml"}, &out, &errb); code != 1 {
		t.Fatal("warnings fail with -fail-on warning")
	}
	if code := run([]string{"diff", "-min", "loud", specs + "pantry-1.0.yaml", specs + "pantry-1.1.yaml"}, &out, &errb); code != 1 {
		t.Fatal("bad level")
	}
	if code := run([]string{"diff", specs + "pantry-1.0.yaml"}, &out, &errb); code != 2 {
		t.Fatal("one file is a usage error")
	}
	errb.Reset()
	if code := run([]string{"diff", specs + "missing.yaml", specs + "pantry-1.0.yaml"}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "missing.yaml") {
		t.Fatal(errb.String())
	}
}

func TestCheck(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"check", specs + "pantry-1.1.yaml"}, &out, &errb); code != 0 || !strings.Contains(out.String(), "0 errors, 0 warnings") {
		t.Fatalf("%d %s", code, out.String())
	}
	out.Reset()
	if code := run([]string{"check", "-format", "json", "../../internal/spec/testdata/shop.yaml"}, &out, &errb); code != 1 || !strings.Contains(out.String(), `"severity": "error"`) {
		t.Fatalf("%d %s", code, out.String())
	}
}

func TestAddresses(t *testing.T) {
	if err := checkAddr("127.0.0.1:1", false); err != nil {
		t.Fatal(err)
	}
	if err := checkAddr("0.0.0.0:1", false); err == nil {
		t.Fatal("0.0.0.0 allowed")
	}
	var out, errb bytes.Buffer
	if code := run([]string{"serve", "-demo", "-listen-any", "-addr", "0.0.0.0:0", "-token", ""}, &out, &errb); code != 1 || !strings.Contains(errb.String(), "needs -token") {
		t.Fatalf("%d %s", code, errb.String())
	}
	if code := run([]string{"serve"}, &out, &errb); code != 2 {
		t.Fatal("serve without files")
	}
	if panelURL("127.0.0.1:1", "t") != "http://127.0.0.1:1/?token=t" || clip("abcdef", 5) != "ab..." {
		t.Fatal("helpers")
	}
}

func TestCheckStrict(t *testing.T) {
	var out, errb bytes.Buffer
	if code := run([]string{"check", specs + "pantry-2.0.yaml"}, &out, &errb); code != 0 {
		t.Fatal("warnings alone pass")
	}
	if code := run([]string{"check", "-strict", specs + "pantry-2.0.yaml"}, &out, &errb); code != 1 {
		t.Fatal("-strict fails on warnings")
	}
}
