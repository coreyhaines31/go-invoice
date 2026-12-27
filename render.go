package invoice

import (
	"strconv"
)

// Lays an invoice out on pages. Long item lists and notes continue on new
// pages, which repeat the table header, and every page gets a footer with the
// invoice number and "Page x of n". All lengths are hundredths of a point.

const (
	margin  = 5400
	footerY = 3000
	bottom  = 7000
	rowLine = 1300
	rowPad  = 1100
	body    = 10
	small   = 9
	ink     = "0.1"
	muted   = "0.4"
)

type page struct {
	width, height uint64
}

func pageDims(size PageSize) page {
	if size == A4 {
		return page{width: 59528, height: 84189}
	}
	return page{width: 61200, height: 79200}
}

// columns holds the positions shared by the table and the totals block.
type columns struct {
	left, right, descX, descWidth, qtyR, unitR, amountR uint64
}

func columnsFor(p page) columns {
	left := uint64(margin)
	right := p.width - margin
	amountR := right - 600
	unitR := amountR - 9600
	qtyR := unitR - 9600
	descX := left + 600
	return columns{left: left, right: right, descX: descX, descWidth: qtyR - 5600 - descX, qtyR: qtyR, unitR: unitR, amountR: amountR}
}

// layout holds the pages written so far and the vertical position on the last one.
type layout struct {
	pages  []*canvas
	y      uint64
	page   page
	cols   columns
	number []byte
}

func (l *layout) top() uint64 { return l.page.height - margin }

func (l *layout) last() *canvas { return l.pages[len(l.pages)-1] }

func str(s string) []byte { return []byte(s) }

func (l *layout) drawTableHeader() {
	c, y, pg := l.cols, l.y, l.last()
	pg.fillRect(c.left, y-2000, c.right-c.left, 2000, "0.93")
	base := y - 1350
	pg.text(c.descX, base, Bold, small, ink, str("Description"))
	pg.textRight(c.qtyR, base, Bold, small, ink, str("Qty"))
	pg.textRight(c.unitR, base, Bold, small, ink, str("Unit price"))
	pg.textRight(c.amountR, base, Bold, small, ink, str("Amount"))
	l.y = y - 2000
}

// newPage starts a continuation page with a short heading.
func (l *layout) newPage() {
	l.pages = append(l.pages, &canvas{})
	top := l.top()
	heading := append(append(str("Invoice "), l.number...), " (continued)"...)
	l.last().text(l.cols.left, top-1000, Bold, body, ink, heading)
	l.y = top - 2600
}

// ensureRoom makes room for h more height, starting a new page when it
// doesn't fit. table repeats the table header on the new page.
func (l *layout) ensureRoom(h uint64, table bool) {
	if l.y >= bottom+h {
		return
	}
	l.newPage()
	if table {
		l.drawTableHeader()
	}
}

// drawParty draws a party's name and lines at x, returning the y below them.
func drawParty(c *canvas, x, top, width, nameSize uint64, p Party) uint64 {
	y := top
	for _, line := range wrap(encodeWinAnsi(p.Name), Bold, nameSize, width) {
		c.text(x, y, Bold, nameSize, ink, line)
		y -= nameSize*100 + 300
	}
	for _, raw := range p.Lines {
		for _, line := range wrap(encodeWinAnsi(raw), Regular, small, width) {
			c.text(x, y, Regular, small, muted, line)
			y -= 1250
		}
	}
	return y
}

func (l *layout) drawHeader(inv *Invoice) {
	c, top, pg := l.cols, l.top(), l.last()
	half := (c.right-c.left)/2 - 1000
	pg.textRight(c.right, top-2000, Bold, 24, ink, str("INVOICE"))
	y := top - 3800
	rows := [][2]string{{"Invoice number", inv.Number}, {"Issue date", inv.IssueDate}, {"Due date", inv.DueDate}}
	for _, row := range rows {
		value := encodeWinAnsi(row[1])
		vw := textWidth(value, Bold, body)
		pg.textRight(c.right, y, Bold, body, ink, value)
		pg.textRight(c.right-vw-1000, y, Regular, body, muted, str(row[0]))
		y -= 1500
	}
	sellerBottom := drawParty(pg, c.left, top-1400, half, 14, inv.Seller)
	y = min(sellerBottom, y) - 1800
	pg.text(c.left, y, Bold, 8, muted, str("BILL TO"))
	afterBuyer := drawParty(pg, c.left, y-1500, half, 11, inv.Buyer)
	l.y = afterBuyer - 1600
}

func (l *layout) drawLine(line Line, digits int) {
	c := l.cols
	desc := wrap(encodeWinAnsi(line.Description), Regular, body, c.descWidth)
	h := uint64(len(desc))*rowLine + rowPad
	l.ensureRoom(h, true)
	y, pg := l.y, l.last()
	base := y - 1500
	for i, d := range desc {
		pg.text(c.descX, base-uint64(i)*rowLine, Regular, body, ink, d)
	}
	pg.textRight(c.qtyR, base, Regular, body, ink, str(FormatTrimmed(line.Quantity, QtyDigits)))
	pg.textRight(c.unitR, base, Regular, body, ink, str(FormatFixed(line.UnitPrice, digits)))
	pg.textRight(c.amountR, base, Regular, body, ink, str(FormatFixed(line.Amount, digits)))
	pg.rule(c.left, c.right, y-h, "0.85", 50)
	l.y = y - h
}

func (l *layout) drawTotals(inv *Invoice) {
	c := l.cols
	rows := uint64(2)
	if inv.Tax != nil {
		rows = 3
	}
	l.ensureRoom(rows*1700+1600, false)
	labelX := c.unitR - 9000
	pg := l.last()
	y := l.y - 1700
	pg.text(labelX, y, Regular, body, muted, str("Subtotal"))
	pg.textRight(c.amountR, y, Regular, body, ink, str(FormatMoney(inv.Subtotal, inv.Currency)))
	if t := inv.Tax; t != nil {
		y -= 1600
		label := t.Label + " (" + FormatTrimmed(t.Rate, RateDigits) + "%)"
		pg.text(labelX, y, Regular, body, muted, encodeWinAnsi(label))
		pg.textRight(c.amountR, y, Regular, body, ink, str(FormatMoney(inv.TaxAmount, inv.Currency)))
	}
	y -= 1000
	pg.rule(labelX, c.right, y, "0.1", 100)
	y -= 1700
	pg.text(labelX, y, Bold, 12, ink, str("Total due"))
	pg.textRight(c.amountR, y, Bold, 12, ink, str(FormatMoney(inv.Total, inv.Currency)))
	l.y = y - 1200
}

func (l *layout) drawNotes(notes string) {
	if notes == "" {
		return
	}
	c := l.cols
	// Keep the heading with at least the first line of the notes.
	l.ensureRoom(1600+1400+rowLine, false)
	l.y -= 1600
	l.last().text(c.left, l.y, Bold, small, muted, str("NOTES"))
	l.y -= 1400
	for _, line := range wrap(encodeWinAnsi(notes), Regular, body, c.right-c.left) {
		l.ensureRoom(rowLine, false)
		l.last().text(c.left, l.y, Regular, body, ink, line)
		l.y -= rowLine
	}
}

func (l *layout) drawFooters() {
	n := len(l.pages)
	c := l.cols
	for i, pg := range l.pages {
		label := append(str("Invoice "), l.number...)
		pg.text(c.left, footerY, Regular, 8, muted, label)
		pageLabel := "Page " + strconv.Itoa(i+1) + " of " + strconv.Itoa(n)
		pg.textRight(c.right, footerY, Regular, 8, muted, str(pageLabel))
	}
}

// RenderPDF renders a validated invoice as the bytes of a PDF file.
func RenderPDF(inv *Invoice) []byte {
	p := pageDims(inv.PageSize)
	l := &layout{
		pages:  []*canvas{{}},
		page:   p,
		cols:   columnsFor(p),
		number: encodeWinAnsi(inv.Number),
	}
	l.y = l.top()
	l.drawHeader(inv)
	l.drawTableHeader()
	digits := CurrencyDigits(inv.Currency)
	for _, line := range inv.Lines {
		l.drawLine(line, digits)
	}
	l.drawTotals(inv)
	l.drawNotes(inv.Notes)
	l.drawFooters()
	title := append(str("Invoice "), l.number...)
	return buildPDF(l.pages, p.width, p.height, title)
}
