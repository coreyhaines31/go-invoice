package invoice

import (
	"bytes"
	"fmt"
	"strconv"
)

// Drawing onto PDF pages and writing the finished file. Positions and sizes
// are hundredths of a point (1/7200 inch), measured from the page's bottom
// left corner, so layout math stays in integers.

// canvas holds one page's content stream.
type canvas struct {
	ops bytes.Buffer
}

// pushNum writes v hundredths as a PDF number: 12345 is "123.45", 1200 is "12".
func pushNum(out *bytes.Buffer, v uint64) {
	out.WriteString(strconv.FormatUint(v/100, 10))
	frac := v % 100
	if frac == 0 {
		return
	}
	out.WriteByte('.')
	if frac < 10 {
		out.WriteByte('0')
	}
	if frac%10 == 0 {
		frac /= 10
	}
	out.WriteString(strconv.FormatUint(frac, 10))
}

// pushPDFString writes text as a PDF literal string, escaping delimiters and
// writing bytes outside printable ASCII as octal.
func pushPDFString(out *bytes.Buffer, text []byte) {
	out.WriteByte('(')
	for _, b := range text {
		switch {
		case b == '(' || b == ')' || b == '\\':
			out.WriteByte('\\')
			out.WriteByte(b)
		case b < 32 || b > 126:
			out.WriteByte('\\')
			out.WriteByte('0' + b/64)
			out.WriteByte('0' + b/8%8)
			out.WriteByte('0' + b%8)
		default:
			out.WriteByte(b)
		}
	}
	out.WriteByte(')')
}

// text draws text with its baseline starting at (x, y). gray is a PDF gray
// level such as "0" (black) or "0.4".
func (c *canvas) text(x, y uint64, font Font, size uint64, gray string, text []byte) {
	if len(text) == 0 {
		return
	}
	if font == Bold {
		c.ops.WriteString("BT /F2 ")
	} else {
		c.ops.WriteString("BT /F1 ")
	}
	c.ops.WriteString(strconv.FormatUint(size, 10))
	c.ops.WriteString(" Tf " + gray + " g 1 0 0 1 ")
	pushNum(&c.ops, x)
	c.ops.WriteByte(' ')
	pushNum(&c.ops, y)
	c.ops.WriteString(" Tm ")
	pushPDFString(&c.ops, text)
	c.ops.WriteString(" Tj ET\n")
}

// textRight draws text whose right edge ends at right.
func (c *canvas) textRight(right, y uint64, font Font, size uint64, gray string, text []byte) {
	w := textWidth(text, font, size)
	x := uint64(0)
	if w <= right {
		x = right - w
	}
	c.text(x, y, font, size, gray, text)
}

// rule draws a horizontal line from x1 to x2.
func (c *canvas) rule(x1, x2, y uint64, gray string, width uint64) {
	c.ops.WriteString("q " + gray + " G ")
	pushNum(&c.ops, width)
	c.ops.WriteString(" w ")
	pushNum(&c.ops, x1)
	c.ops.WriteByte(' ')
	pushNum(&c.ops, y)
	c.ops.WriteString(" m ")
	pushNum(&c.ops, x2)
	c.ops.WriteByte(' ')
	pushNum(&c.ops, y)
	c.ops.WriteString(" l S Q\n")
}

// fillRect draws a filled rectangle with its bottom left corner at (x, y).
func (c *canvas) fillRect(x, y, w, h uint64, gray string) {
	c.ops.WriteString("q " + gray + " g ")
	for i, v := range []uint64{x, y, w, h} {
		if i > 0 {
			c.ops.WriteByte(' ')
		}
		pushNum(&c.ops, v)
	}
	c.ops.WriteString(" re f Q\n")
}

// buildPDF assembles a PDF 1.4 file from page content streams. Objects 1 to
// 5 are the catalog, page tree, both fonts and the document info; each page
// then takes two objects, the page and its content stream. The output depends
// only on the arguments, so the same invoice always gives the same bytes.
func buildPDF(pages []*canvas, width, height uint64, title []byte) []byte {
	var out bytes.Buffer
	var offsets []int
	begin := func(num int) {
		offsets = append(offsets, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n", num)
	}
	out.WriteString("%PDF-1.4\n%")
	// A comment with bytes above 127 tells transfer tools the file is binary.
	out.Write([]byte{0xE2, 0xE3, 0xCF, 0xD3})
	out.WriteByte('\n')

	begin(1)
	out.WriteString("<< /Type /Catalog /Pages 2 0 R >>\nendobj\n")

	begin(2)
	out.WriteString("<< /Type /Pages /Kids [")
	for i := range pages {
		if i > 0 {
			out.WriteByte(' ')
		}
		fmt.Fprintf(&out, "%d 0 R", 6+2*i)
	}
	fmt.Fprintf(&out, "] /Count %d >>\nendobj\n", len(pages))

	begin(3)
	out.WriteString("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica /Encoding /WinAnsiEncoding >>\nendobj\n")
	begin(4)
	out.WriteString("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica-Bold /Encoding /WinAnsiEncoding >>\nendobj\n")

	begin(5)
	out.WriteString("<< /Title ")
	pushPDFString(&out, title)
	out.WriteString(" /Producer (go-invoice) >>\nendobj\n")

	for i, page := range pages {
		num := 6 + 2*i
		begin(num)
		out.WriteString("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 ")
		pushNum(&out, width)
		out.WriteByte(' ')
		pushNum(&out, height)
		fmt.Fprintf(&out, "] /Resources << /Font << /F1 3 0 R /F2 4 0 R >> >> /Contents %d 0 R >>\nendobj\n", num+1)

		ops := page.ops.Bytes()
		begin(num + 1)
		fmt.Fprintf(&out, "<< /Length %d >>\nstream\n", len(ops))
		out.Write(ops)
		out.WriteString("\nendstream\nendobj\n")
	}

	// Each cross-reference entry is exactly 20 bytes, as the format requires.
	xrefAt := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(offsets)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R /Info 5 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets)+1, xrefAt)
	return out.Bytes()
}
