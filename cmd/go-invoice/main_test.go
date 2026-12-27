package main

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"
)

const smallInvoice = `{
  "invoice_number": "T-1",
  "issue_date": "2026-01-01",
  "due_date": "2026-01-31",
  "currency": "USD",
  "seller": { "name": "Seller" },
  "buyer": { "name": "Buyer" },
  "items": [{ "description": "Widget", "quantity": 3, "unit_price": "0.99" }],
  "tax": { "rate": 10 }
}`

// inTempDir runs the test in an empty directory holding the given files.
func inTempDir(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	t.Chdir(dir)
	for name, content := range files {
		if err := os.WriteFile(name, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func runCLI(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = run(args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func dirEntries(t *testing.T) []string {
	t.Helper()
	entries, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestAValidInvoiceIsWrittenAsAPDFAndItsTotalsPrinted(t *testing.T) {
	inTempDir(t, map[string]string{"in.json": smallInvoice})
	code, out, errOut := runCLI("in.json", "out.pdf")
	if code != exitOK || errOut != "" {
		t.Fatalf("exit %d, stderr %q", code, errOut)
	}
	pdf, err := os.ReadFile("out.pdf")
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("out.pdf is not a PDF: %v", err)
	}
	// 3 x 0.99 = 2.97; 10% tax = 0.297 -> 0.30; total 3.27
	if want := "wrote out.pdf\ninvoice T-1: 1 item, subtotal USD 2.97, tax USD 0.30, total USD 3.27\n"; out != want {
		t.Errorf("stdout = %q; want %q", out, want)
	}
	if info, _ := os.Stat("out.pdf"); info.Mode().Perm() != 0o644 {
		t.Errorf("mode = %v; want 0644", info.Mode().Perm())
	}
	// Only the input and the output remain: no temporary file is left.
	if names := dirEntries(t); strings.Join(names, ",") != "in.json,out.pdf" {
		t.Errorf("directory holds %q", names)
	}
}

func TestAnExistingOutputIsReplaced(t *testing.T) {
	inTempDir(t, map[string]string{"in.json": smallInvoice, "out.pdf": "old"})
	if code, _, _ := runCLI("in.json", "out.pdf"); code != exitOK {
		t.Fatalf("exit %d", code)
	}
	if pdf, _ := os.ReadFile("out.pdf"); !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Error("out.pdf was not replaced")
	}
}

func TestCheckPrintsTotalsWithoutWritingAFile(t *testing.T) {
	inTempDir(t, map[string]string{"in.json": strings.Replace(smallInvoice, `"tax": { "rate": 10 }`, `"notes": "n"`, 1)})
	code, out, _ := runCLI("--check", "in.json")
	if code != exitOK || out != "invoice T-1: 1 item, subtotal USD 2.97, total USD 2.97\n" {
		t.Errorf("exit %d, stdout %q", code, out)
	}
	if names := dirEntries(t); len(names) != 1 {
		t.Errorf("directory holds %q", names)
	}
}

func TestSummaryCountsItems(t *testing.T) {
	inTempDir(t, map[string]string{"in.json": strings.Replace(smallInvoice, `"items": [`,
		`"items": [{ "description": "Other", "quantity": 1, "unit_price": "1" }, `, 1)})
	if _, out, _ := runCLI("--check", "in.json"); !strings.HasPrefix(out, "invoice T-1: 2 items, subtotal USD 3.97,") {
		t.Errorf("stdout %q", out)
	}
}

func TestInvalidInputExits1AndWritesNothing(t *testing.T) {
	inTempDir(t, map[string]string{"bad.json": strings.Replace(smallInvoice, `"quantity": 3`, `"quantity": -3`, 1)})
	code, out, errOut := runCLI("bad.json", "out.pdf")
	if code != exitInvalid || out != "" {
		t.Errorf("exit %d, stdout %q", code, out)
	}
	if want := "error: bad.json: items[0].quantity: \"-3\" is not a plain decimal number\n"; errOut != want {
		t.Errorf("stderr = %q; want %q", errOut, want)
	}
	if _, err := os.Stat("out.pdf"); !errors.Is(err, os.ErrNotExist) {
		t.Error("out.pdf was written")
	}
	if code, _, _ := runCLI("--check", "bad.json"); code != exitInvalid {
		t.Errorf("--check exit %d", code)
	}
}

func TestUsageErrorsExit2(t *testing.T) {
	inTempDir(t, map[string]string{"same.json": smallInvoice})
	for _, args := range [][]string{
		{},
		{"only.json"},
		{"a.json", "b.pdf", "c"},
		{"--bogus", "x"},
		{"--check"},
		{"--check", "a.json", "b"},
		{"same.json", "same.json"},
		{"same.json", "./same.json"},
	} {
		code, out, errOut := runCLI(args...)
		if code != exitUsage || out != "" || errOut == "" {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", args, code, out, errOut)
		}
	}
	if _, _, errOut := runCLI(); !strings.HasPrefix(errOut, "usage: go-invoice INPUT.json OUTPUT.pdf\n") {
		t.Errorf("usage stderr = %q", errOut)
	}
	if _, _, errOut := runCLI("same.json", "./same.json"); errOut != "error: the output file must not be the input file\n" {
		t.Errorf("same-file stderr = %q", errOut)
	}
	if got, _ := os.ReadFile("same.json"); string(got) != smallInvoice {
		t.Error("the input was overwritten")
	}
	for _, flag := range []string{"-h", "--help"} {
		code, out, _ := runCLI(flag)
		if code != exitOK || out != usage {
			t.Errorf("%s: exit %d, stdout %q", flag, code, out)
		}
	}
}

func TestFileErrorsExit3(t *testing.T) {
	inTempDir(t, map[string]string{"in.json": smallInvoice})
	if err := os.Mkdir("adir", 0o755); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"missing.json", "out.pdf"}, "error: cannot read missing.json: no such file\n"},
		{[]string{"--check", "missing.json"}, "error: cannot read missing.json: no such file\n"},
		{[]string{"adir", "out.pdf"}, "error: cannot read adir: is a directory\n"},
		{[]string{"in.json/x", "out.pdf"}, "error: cannot read in.json/x: a parent is not a directory\n"},
		{[]string{"in.json", "nodir/out.pdf"}, "error: cannot write nodir/out.pdf: no such file\n"},
		{[]string{"in.json", "adir"}, "error: cannot write adir: is a directory\n"},
	}
	for _, c := range cases {
		code, out, errOut := runCLI(c.args...)
		if code != exitIO || out != "" || errOut != c.want {
			t.Errorf("%q: exit %d, stdout %q, stderr %q; want %q", c.args, code, out, errOut, c.want)
		}
	}
	if names := dirEntries(t); strings.Join(names, ",") != "adir,in.json" {
		t.Errorf("a failed write left %q", names)
	}
	if entries, _ := os.ReadDir("adir"); len(entries) != 0 {
		t.Errorf("a failed write left files in adir")
	}
}

func TestUnwritableOutputDirectoryExits3(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to read-only directories")
	}
	inTempDir(t, map[string]string{"in.json": smallInvoice})
	if err := os.Mkdir("locked", 0o555); err != nil {
		t.Fatal(err)
	}
	code, _, errOut := runCLI("in.json", "locked/out.pdf")
	if code != exitIO || errOut != "error: cannot write locked/out.pdf: permission denied\n" {
		t.Errorf("exit %d, stderr %q", code, errOut)
	}
}

type brokenPipe struct{}

func (brokenPipe) Write([]byte) (int, error) { return 0, errors.New("broken pipe") }

func TestAFailedStdoutWriteExits3(t *testing.T) {
	inTempDir(t, map[string]string{"in.json": smallInvoice})
	var errOut bytes.Buffer
	if code := run([]string{"--check", "in.json"}, brokenPipe{}, &errOut); code != exitIO {
		t.Errorf("--check exit %d; want %d", code, exitIO)
	}
	if code := run([]string{"--help"}, brokenPipe{}, &errOut); code != exitIO {
		t.Errorf("--help exit %d; want %d", code, exitIO)
	}
}
