package invoice

import (
	"bytes"
	"strconv"
	"strings"
	"testing"
)

func renderFixture(t *testing.T, path string) []byte {
	t.Helper()
	return RenderPDF(loadFixture(t, path))
}

func readBack(t *testing.T, data []byte) readback {
	t.Helper()
	r, err := readPDF(data)
	if err != nil {
		t.Fatalf("PDF does not read back: %v", err)
	}
	return r
}

func wantText(t *testing.T, text string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(text, w) {
			t.Errorf("PDF text is missing %q", w)
		}
	}
}

func TestABasicInvoiceRendersAsAValidOnePagePDFWithItsTotals(t *testing.T) {
	r := readBack(t, renderFixture(t, "fixtures/basic.json"))
	if r.pages != 1 {
		t.Errorf("pages = %d; want 1", r.pages)
	}
	wantText(t, r.text(), "INVOICE", "INV-1001", "2026-12-01", "2026-12-31", "Northwind Studio LLC",
		"Tax ID: 12-3456789", "Contoso Coffee Co.", "Portland, OR 97201", "Hosting (monthly)", "7.5",
		"239.88", "1,125.00", "USD 3,864.88", "Sales tax (8.25%)", "USD 318.85", "USD 4,183.73",
		"NOTES", "Thank you for your business!", "Page 1 of 1")
}

func TestEveryXrefEntryPointsAtItsObject(t *testing.T) {
	// Catalog, pages, two fonts, info, one page and its contents.
	if r := readBack(t, renderFixture(t, "fixtures/basic.json")); r.objects != 7 {
		t.Errorf("one-page invoice has %d objects; want 7", r.objects)
	}
	// Four pages take two objects each.
	if r := readBack(t, renderFixture(t, "fixtures/many_items.json")); r.objects != 13 {
		t.Errorf("four-page invoice has %d objects; want 13", r.objects)
	}
}

func TestLongItemListsContinueOnMorePages(t *testing.T) {
	r := readBack(t, renderFixture(t, "fixtures/many_items.json"))
	if r.pages != 4 {
		t.Errorf("pages = %d; want 4", r.pages)
	}
	n := strconv.Itoa(r.pages)
	wantText(t, r.text(), "Page 1 of "+n, "Page "+n+" of "+n, "Invoice INV-LONG-60 (continued)",
		"Line item 1", "Line item 59", "USD 600.00", "USD 30.00", "USD 630.00")
	// Continuation pages repeat the table header.
	for i, text := range r.texts[1:] {
		if strings.Contains(text, "Line item") && !strings.Contains(text, "Unit price") {
			t.Errorf("page %d has items but no table header", i+2)
		}
	}
}

func TestTheNotesHeadingStaysOnThePageWithTheNotes(t *testing.T) {
	r := readBack(t, renderFixture(t, "fixtures/many_items.json"))
	found := false
	for _, text := range r.texts {
		if strings.Contains(text, "NOTES") {
			found = true
			if !strings.Contains(text, "Sixty items") {
				t.Error("the NOTES heading is on a different page from the notes")
			}
		}
	}
	if !found {
		t.Error("no NOTES heading")
	}
}

func TestZeroDecimalCurrenciesAndMissingTaxPrintCorrectly(t *testing.T) {
	jpy := readBack(t, renderFixture(t, "fixtures/jpy.json")).text()
	wantText(t, jpy, "33,333", "JPY 10,000", "JPY 109,999", "Consumption tax (10%)")
	eur := readBack(t, renderFixture(t, "fixtures/eur_no_tax.json")).text()
	wantText(t, eur, "EUR 252.38", "102.38", "Müller Übersetzungen", "Café Olé GmbH", "40212 Düsseldorf")
	if strings.Contains(eur, "Tax") {
		t.Error("an invoice without tax shows a tax line")
	}
}

func TestDifferentInvoicesGiveDifferentFilesAndOneInvoiceGivesTheSameBytes(t *testing.T) {
	a := renderFixture(t, "fixtures/basic.json")
	a2 := renderFixture(t, "fixtures/basic.json")
	b := renderFixture(t, "fixtures/jpy.json")
	c := renderFixture(t, "fixtures/eur_no_tax.json")
	if !bytes.Equal(a, a2) {
		t.Error("the same invoice gave different bytes")
	}
	if bytes.Equal(a, b) || bytes.Equal(a, c) || bytes.Equal(b, c) {
		t.Error("different invoices gave the same bytes")
	}
}

func TestA4InvoicesUseAnA4MediaBox(t *testing.T) {
	if got := readBack(t, renderFixture(t, "fixtures/eur_no_tax.json")).mediaBox; got != "0 0 595.28 841.89" {
		t.Errorf("A4 media box = %q", got)
	}
	if got := readBack(t, renderFixture(t, "fixtures/basic.json")).mediaBox; got != "0 0 612 792" {
		t.Errorf("Letter media box = %q", got)
	}
}

func TestTheTitleNamesTheInvoice(t *testing.T) {
	data := renderFixture(t, "fixtures/basic.json")
	if !bytes.Contains(data, []byte("<< /Title (Invoice INV-1001) /Producer (go-invoice) >>")) {
		t.Error("document info has no title")
	}
}

func TestTextIsEncodedAsWinAnsiAndEscapedForPDFStrings(t *testing.T) {
	got := encodeWinAnsi("Müller € “ok” 日\tx\r\n")
	want := []byte{77, 0xFC, 108, 108, 101, 114, 32, 0x80, 32, 0x93, 111, 107, 0x94, 32, 63, 32, 'x', '\n'}
	if !bytes.Equal(got, want) {
		t.Errorf("encodeWinAnsi = %v; want %v", got, want)
	}
	var out bytes.Buffer
	pushPDFString(&out, []byte{'(', ')', '\\', 0xFC, '\n'})
	if out.String() != `(\(\)\\\374\012)` {
		t.Errorf("pushPDFString = %s", out.String())
	}
}

func TestTextOutsideWinAnsiPrintsAsQuestionMarks(t *testing.T) {
	inv, err := Parse([]byte(strings.Replace(valid, `"Widget"`, `"Widget 日本 \u0001"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	wantText(t, readBack(t, RenderPDF(inv)).text(), "Widget ?? ?")
}

func TestWrappedLinesFitTheirWidthAndKeepEveryWord(t *testing.T) {
	text := []byte("one two three four five six seven eight nine ten eleven twelve")
	const max = 6000
	lines := wrap(text, Regular, 10, max)
	if len(lines) < 2 {
		t.Fatalf("%d lines; want several", len(lines))
	}
	for _, line := range lines {
		if w := textWidth(line, Regular, 10); w > max {
			t.Errorf("line %q is %d wide", line, w)
		}
	}
	if joined := bytes.Join(lines, []byte(" ")); !bytes.Equal(joined, text) {
		t.Errorf("joined lines = %q", joined)
	}
	// A word wider than the column is split rather than overflowing.
	long := wrap([]byte("Supercalifragilisticexpialidocious"), Bold, 10, 5000)
	if len(long) < 2 {
		t.Errorf("long word was not split: %q", long)
	}
	var rejoined []byte
	for _, line := range long {
		rejoined = append(rejoined, line...)
		if textWidth(line, Bold, 10) > 5000 {
			t.Errorf("split line %q overflows", line)
		}
	}
	if string(rejoined) != "Supercalifragilisticexpialidocious" {
		t.Errorf("split word lost letters: %q", rejoined)
	}
	// Line breaks in the input start new lines, and blank lines are kept.
	if got := wrap([]byte("a\nb"), Regular, 10, max); len(got) != 2 {
		t.Errorf("a\\nb wraps to %q", got)
	}
	if got := wrap([]byte("a\n\nb"), Regular, 10, max); len(got) != 3 || len(got[1]) != 0 {
		t.Errorf("a\\n\\nb wraps to %q", got)
	}
	// Runs of spaces collapse at line breaks.
	if got := wrap([]byte("a   b"), Regular, 10, 700); len(got) != 2 || string(got[0]) != "a" || string(got[1]) != "b" {
		t.Errorf("a   b wraps to %q", got)
	}
}

func TestWidthsComeFromTheHelveticaMetrics(t *testing.T) {
	// "Hi" is H (722) + i (222) at 10 pt: 9.44 pt.
	if w := textWidth([]byte("Hi"), Regular, 10); w != 944 {
		t.Errorf("regular Hi = %d; want 944", w)
	}
	// Bold H (722) + i (278): 10 pt.
	if w := textWidth([]byte("Hi"), Bold, 10); w != 1000 {
		t.Errorf("bold Hi = %d; want 1000", w)
	}
	// Accented capitals and other high bytes use estimates.
	if w := textWidth([]byte{0xDC, 0xFC}, Regular, 10); w != 722+556 {
		t.Errorf("Üü = %d", w)
	}
	var out bytes.Buffer
	for i, v := range []uint64{12345, 1200, 705, 750, 0} {
		if i > 0 {
			out.WriteByte(' ')
		}
		pushNum(&out, v)
	}
	if out.String() != "123.45 12 7.05 7.5 0" {
		t.Errorf("pushNum = %q", out.String())
	}
}

func TestLongNotesAndPartyNamesWrapAndContinue(t *testing.T) {
	notes := strings.Repeat("All work is billed monthly and payable in thirty days. ", 120)
	src := strings.Replace(valid, `"tax": { "rate": 10 }`, `"tax": { "rate": 10 }, "notes": "`+strings.TrimSpace(notes[:1990])+`"`, 1)
	src = strings.Replace(src, `"name": "Seller"`, `"name": "`+strings.Repeat("Very Long Seller Name ", 6)+`"`, 1)
	inv, err := Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	r := readBack(t, RenderPDF(inv))
	if r.pages != 1 {
		t.Errorf("pages = %d; want 1", r.pages)
	}
	for _, line := range strings.Split(r.text(), "\n") {
		if w := textWidth([]byte(line), Bold, 14); strings.HasPrefix(line, "Very Long") && w > 25000 {
			t.Errorf("seller name line %q is too wide", line)
		}
	}
	// Notes long enough to overflow one page continue on the next.
	src = strings.Replace(src, `"items": [{ "description": "Widget", "quantity": 3, "unit_price": "0.99" }]`,
		`"items": [`+strings.TrimSuffix(strings.Repeat(`{ "description": "Widget", "quantity": 3, "unit_price": "0.99" },`, 25), ",")+`]`, 1)
	inv, err = Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	r = readBack(t, RenderPDF(inv))
	if r.pages != 2 || !strings.Contains(r.texts[1], "Invoice T-1 (continued)") || !strings.Contains(r.texts[1], "thirty days") {
		t.Errorf("notes did not continue on page 2: %d pages", r.pages)
	}
}
