package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// End-to-end tests run this test binary as the real command in a child
// process, using only the local fixtures. When qpdf and poppler-utils are
// installed they also validate each PDF and read its text back.

const runAsCommand = "GO_INVOICE_RUN_AS_COMMAND"

func TestMain(m *testing.M) {
	if os.Getenv(runAsCommand) == "1" {
		os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
	}
	os.Exit(m.Run())
}

type result struct {
	code           int
	stdout, stderr string
}

// command runs go-invoice with args in a child process.
func command(t *testing.T, args ...string) result {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(exe, args...)
	cmd.Env = append(os.Environ(), runAsCommand+"=1")
	var out, errOut bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err = cmd.Run()
	var exitErr *exec.ExitError
	if err != nil && !errors.As(err, &exitErr) {
		t.Fatal(err)
	}
	return result{cmd.ProcessState.ExitCode(), out.String(), errOut.String()}
}

func fixture(name string) string {
	return filepath.Join("..", "..", "fixtures", name)
}

func hasTools(names ...string) bool {
	for _, n := range names {
		if _, err := exec.LookPath(n); err != nil {
			return false
		}
	}
	return true
}

// pdfinfoPages returns the value of pdfinfo's "Pages:" line.
func pdfinfoPages(info string) string {
	for _, line := range strings.Split(info, "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "Pages:" {
			return f[1]
		}
	}
	return ""
}

func TestEndToEndValidFixtures(t *testing.T) {
	tmp := t.TempDir()
	pdfTools := hasTools("qpdf", "pdftotext", "pdfinfo")
	// Fixture, expected page count, its summary line, then strings the PDF
	// text must contain. Totals were worked out by hand.
	cases := []struct {
		name    string
		pages   string
		summary string
		want    []string
	}{
		{"basic", "1", "invoice INV-1001: 3 items, subtotal USD 3,864.88, tax USD 318.85, total USD 4,183.73",
			[]string{"INV-1001", "USD 3,864.88", "Sales tax (8.25%)", "USD 318.85", "USD 4,183.73", "239.88"}},
		{"eur_no_tax", "1", "invoice 2026-0042: 2 items, subtotal EUR 252.38, total EUR 252.38",
			[]string{"Müller Übersetzungen", "Café Olé GmbH", "102.38", "EUR 252.38"}},
		{"jpy", "1", "invoice JP-7: 1 item, subtotal JPY 99,999, tax JPY 10,000, total JPY 109,999",
			[]string{"33,333", "JPY 10,000", "JPY 109,999"}},
		{"many_items", "4", "invoice INV-LONG-60: 60 items, subtotal USD 600.00, tax USD 30.00, total USD 630.00",
			[]string{"Line item 60", "USD 600.00", "USD 30.00", "USD 630.00", "Page 4 of 4"}},
	}
	pdfs := map[string][]byte{}
	for _, c := range cases {
		out := filepath.Join(tmp, c.name+".pdf")
		r := command(t, fixture(c.name+".json"), out)
		if r.code != exitOK || r.stdout != "wrote "+out+"\n"+c.summary+"\n" || r.stderr != "" {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", c.name, r.code, r.stdout, r.stderr)
			continue
		}
		if r := command(t, "--check", fixture(c.name+".json")); r.code != exitOK || r.stdout != c.summary+"\n" {
			t.Errorf("%s --check: exit %d, stdout %q", c.name, r.code, r.stdout)
		}
		pdfs[c.name], _ = os.ReadFile(out)
		if !pdfTools {
			continue
		}
		if b, err := exec.Command("qpdf", "--check", out).CombinedOutput(); err != nil {
			t.Errorf("%s: qpdf --check: %v\n%s", c.name, err, b)
		}
		info, _ := exec.Command("pdfinfo", out).Output()
		if got := pdfinfoPages(string(info)); got != c.pages {
			t.Errorf("%s: pdfinfo says %q pages; want %s", c.name, got, c.pages)
		}
		text, err := exec.Command("pdftotext", "-layout", out, "-").Output()
		if err != nil {
			t.Errorf("%s: pdftotext: %v", c.name, err)
		}
		for _, w := range c.want {
			if !strings.Contains(string(text), w) {
				t.Errorf("%s: pdftotext output is missing %q", c.name, w)
			}
		}
	}
	if !pdfTools {
		t.Log("qpdf or poppler-utils not installed; skipped the external PDF checks")
	}

	again := filepath.Join(tmp, "basic2.pdf")
	command(t, fixture("basic.json"), again)
	if b, _ := os.ReadFile(again); !bytes.Equal(b, pdfs["basic"]) {
		t.Error("the same input gave different bytes")
	}
	for _, other := range []string{"eur_no_tax", "jpy", "many_items"} {
		if bytes.Equal(pdfs["basic"], pdfs[other]) {
			t.Errorf("basic and %s are identical", other)
		}
	}
}

func TestEndToEndInvalidFixturesExit1AndWriteNothing(t *testing.T) {
	files, _ := filepath.Glob(fixture("invalid/*.json"))
	if len(files) == 0 {
		t.Fatal("no invalid fixtures")
	}
	out := filepath.Join(t.TempDir(), "invalid.pdf")
	for _, f := range files {
		r := command(t, f, out)
		if r.code != exitInvalid || !strings.HasPrefix(r.stderr, "error: "+f+": ") || r.stdout != "" {
			t.Errorf("%s: exit %d, stderr %q", filepath.Base(f), r.code, r.stderr)
		}
		if _, err := os.Stat(out); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s: wrote a file", filepath.Base(f))
		}
	}
}

func TestEndToEndUsageAndFileErrors(t *testing.T) {
	tmp := t.TempDir()
	if r := command(t); r.code != exitUsage {
		t.Errorf("no arguments: exit %d", r.code)
	}
	if r := command(t, "--help"); r.code != exitOK || r.stdout != usage {
		t.Errorf("--help: exit %d, stdout %q", r.code, r.stdout)
	}
	r := command(t, fixture("does-not-exist.json"), filepath.Join(tmp, "x.pdf"))
	if r.code != exitIO || r.stderr != "error: cannot read "+fixture("does-not-exist.json")+": no such file\n" {
		t.Errorf("missing input: exit %d, stderr %q", r.code, r.stderr)
	}
}
