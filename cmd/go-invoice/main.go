// Command go-invoice reads an invoice written as JSON and writes it as a PDF.
//
//	go-invoice INPUT.json OUTPUT.pdf
//	go-invoice --check INPUT.json
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	invoice "github.com/coreyhaines31/go-invoice"
)

// Exit statuses.
const (
	exitOK      = 0
	exitInvalid = 1
	exitUsage   = 2
	exitIO      = 3
)

const usage = `usage: go-invoice INPUT.json OUTPUT.pdf
       go-invoice --check INPUT.json

Reads an invoice from INPUT.json and writes it as a PDF to OUTPUT.pdf.
--check validates the invoice and prints its totals without writing a file.

Exit status: 0 success, 1 invalid invoice, 2 usage error, 3 file error.
`

func ioMessage(err error, doing, path string) string {
	why := "I/O error"
	switch {
	case errors.Is(err, fs.ErrNotExist):
		why = "no such file"
	case errors.Is(err, fs.ErrPermission):
		why = "permission denied"
	case errors.Is(err, syscall.EISDIR):
		why = "is a directory"
	case errors.Is(err, syscall.ENOTDIR):
		why = "a parent is not a directory"
	}
	return "error: cannot " + doing + " " + path + ": " + why
}

func summary(inv *invoice.Invoice) string {
	items := fmt.Sprintf("%d items", len(inv.Lines))
	if len(inv.Lines) == 1 {
		items = "1 item"
	}
	s := "invoice " + inv.Number + ": " + items + ", subtotal " + invoice.FormatMoney(inv.Subtotal, inv.Currency)
	if inv.Tax != nil {
		s += ", tax " + invoice.FormatMoney(inv.TaxAmount, inv.Currency)
	}
	return s + ", total " + invoice.FormatMoney(inv.Total, inv.Currency)
}

// sameFile reports whether two paths name one file, so writing the output
// can't replace the input.
func sameFile(a, b string) bool {
	if a == b {
		return true
	}
	sa, errA := os.Stat(a)
	sb, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(sa, sb)
}

// writeAtomic writes data to a temporary file next to path and renames it
// into place, so a failed run never leaves a half-written file.
func writeAtomic(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".tmp-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil {
		err = os.Chmod(tmp, 0o644)
	}
	if err == nil {
		err = os.Rename(tmp, path)
		// os.Rename reports EEXIST when path is a directory.
		if info, serr := os.Stat(path); err != nil && serr == nil && info.IsDir() {
			err = syscall.EISDIR
		}
	}
	if err != nil {
		os.Remove(tmp)
	}
	return err
}

// run runs the command with args (not including the program name) and
// returns its exit status.
func run(args []string, stdout, stderr io.Writer) int {
	// say prints to stdout, returning exitIO when stdout can't be written,
	// such as a closed pipe.
	say := func(text string) int {
		if _, err := io.WriteString(stdout, text); err != nil {
			return exitIO
		}
		return exitOK
	}
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		return say(usage)
	}
	checkOnly := len(args) == 2 && args[0] == "--check"
	if len(args) != 2 || (!checkOnly && strings.HasPrefix(args[0], "-")) {
		fmt.Fprintln(stderr, strings.TrimSpace(usage))
		return exitUsage
	}
	input := args[0]
	if checkOnly {
		input = args[1]
	} else if sameFile(args[0], args[1]) {
		fmt.Fprintln(stderr, "error: the output file must not be the input file")
		return exitUsage
	}
	src, err := os.ReadFile(input)
	if err != nil {
		fmt.Fprintln(stderr, ioMessage(err, "read", input))
		return exitIO
	}
	inv, err := invoice.Parse(src)
	if err != nil {
		fmt.Fprintln(stderr, "error: "+input+": "+err.Error())
		return exitInvalid
	}
	if checkOnly {
		return say(summary(inv) + "\n")
	}
	output := args[1]
	if err := writeAtomic(output, invoice.RenderPDF(inv)); err != nil {
		fmt.Fprintln(stderr, ioMessage(err, "write", output))
		return exitIO
	}
	return say("wrote " + output + "\n" + summary(inv) + "\n")
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}
