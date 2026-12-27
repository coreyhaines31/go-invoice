package invoice

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strconv"
	"strings"
)

// Party is the seller or the buyer.
type Party struct {
	Name string
	// Lines holds the address lines, then the email, phone and tax ID when given.
	Lines []string
}

// Line is one invoice item.
type Line struct {
	Description string
	// Quantity is in thousandths of a unit (QtyDigits).
	Quantity uint64
	// UnitPrice is in minor currency units.
	UnitPrice uint64
	// Amount is Quantity × UnitPrice, rounded half up to a minor unit.
	Amount uint64
}

// Tax is the single tax applied to the whole invoice.
type Tax struct {
	Label string
	// Rate is in thousandths of a percent (RateDigits): 8.25% is 8250.
	Rate uint64
}

// PageSize is the paper size of the rendered PDF.
type PageSize int

const (
	Letter PageSize = iota
	A4
)

// Invoice is a validated invoice with its totals calculated.
type Invoice struct {
	Number    string
	IssueDate string
	DueDate   string
	Currency  string
	Seller    Party
	Buyer     Party
	Lines     []Line
	Tax       *Tax
	Notes     string
	PageSize  PageSize
	Subtotal  uint64
	TaxAmount uint64
	Total     uint64
}

const (
	maxItems    = 1000
	maxText     = 2000
	maxQuantity = 1_000_000_000_000
	// Short fields sit in fixed spots on the page.
	maxShort = 40
)

// Parse reads, validates and totals an invoice from JSON bytes. Every error
// it returns is an *InvalidInput naming the bad field.
func Parse(src []byte) (*Invoice, error) {
	dec := json.NewDecoder(bytes.NewReader(src))
	dec.UseNumber()
	r := &reader{dec: dec, src: src}
	return r.readInvoice()
}

// reader walks the JSON token stream, so it can refuse repeated keys and keep
// numbers as their exact digits.
type reader struct {
	dec *json.Decoder
	src []byte
}

// token returns the next JSON token, turning syntax errors into InvalidInput.
func (r *reader) token() (json.Token, error) {
	t, err := r.dec.Token()
	if err != nil {
		return nil, r.syntaxError(err)
	}
	return t, nil
}

// syntaxError describes why src is not valid JSON. The token stream stops at
// the first problem but doesn't report its position reliably, so the whole
// document is scanned again for the message and position.
func (r *reader) syntaxError(err error) error {
	offset := int64(len(r.src))
	msg := "unexpected end of JSON input"
	var raw json.RawMessage
	var se *json.SyntaxError
	if errors.As(json.Unmarshal(r.src, &raw), &se) {
		// Offset counts the bytes read, including the one that was refused.
		// Running out of input is reported at the end.
		msg = se.Error()
		if msg != "unexpected end of JSON input" {
			offset = min(max(se.Offset-1, 0), offset)
		}
	} else if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		msg = err.Error()
	}
	line, col := position(r.src, offset)
	return refuse("", "invalid JSON: "+msg+" at line "+strconv.Itoa(line)+", column "+strconv.Itoa(col))
}

// position turns a byte offset into a 1-based line and column.
func position(src []byte, offset int64) (line, col int) {
	if offset > int64(len(src)) {
		offset = int64(len(src))
	}
	before := src[:offset]
	line = bytes.Count(before, []byte("\n")) + 1
	col = len(before) - bytes.LastIndexByte(before, '\n')
	return line, col
}

func kindName(t json.Token) string {
	switch v := t.(type) {
	case nil:
		return "null"
	case bool:
		return "a boolean"
	case json.Number:
		return "a number"
	case string:
		return "a string"
	case json.Delim:
		if v == '[' {
			return "an array"
		}
	}
	return "an object"
}

func expectDelim(t json.Token, want json.Delim, path string) error {
	if d, ok := t.(json.Delim); ok && d == want {
		return nil
	}
	name := "an object"
	if want == '[' {
		name = "an array"
	}
	return refuse(path, "must be "+name+", found "+kindName(t))
}

func joinPath(base, key string) string {
	if base == "" {
		return key
	}
	return base + "." + key
}

// object reads the fields of an object whose '{' was just read, calling fn
// with each key, its path and the first token of its value. fn must consume
// the whole value. Repeated keys are refused, so {"total": 1, "total": 2}
// can't pick one silently.
func (r *reader) object(path string, fn func(key, p string, v json.Token) error) error {
	seen := map[string]bool{}
	for r.dec.More() {
		kt, err := r.token()
		if err != nil {
			return err
		}
		key, _ := kt.(string)
		p := joinPath(path, key)
		if seen[key] {
			return refuse(p, "appears more than once")
		}
		seen[key] = true
		v, err := r.token()
		if err != nil {
			return err
		}
		if err := fn(key, p, v); err != nil {
			return err
		}
	}
	_, err := r.token()
	return err
}

// array reads the elements of an array whose '[' was just read, calling fn
// with each index and the first token of its value.
func (r *reader) array(fn func(i int, v json.Token) error) error {
	for i := 0; r.dec.More(); i++ {
		v, err := r.token()
		if err != nil {
			return err
		}
		if err := fn(i, v); err != nil {
			return err
		}
	}
	_, err := r.token()
	return err
}

// skip consumes the rest of a value that starts with t.
func (r *reader) skip(t json.Token) error {
	d, ok := t.(json.Delim)
	if !ok || (d != '{' && d != '[') {
		return nil
	}
	for depth := 1; depth > 0; {
		t, err := r.token()
		if err != nil {
			return err
		}
		if d, ok := t.(json.Delim); ok {
			if d == '{' || d == '[' {
				depth++
			} else {
				depth--
			}
		}
	}
	return nil
}

func unknownKey(path string) error {
	return refuse(path, "is not a known field")
}

// readText reads a string field: trimmed, at most maxText bytes, and
// non-empty when required.
func readText(t json.Token, path string, required bool) (string, error) {
	s, ok := t.(string)
	if !ok {
		return "", refuse(path, "must be a string, found "+kindName(t))
	}
	s = strings.TrimSpace(s)
	if required && s == "" {
		return "", refuse(path, "must not be empty")
	}
	if len(s) > maxText {
		return "", refuse(path, "is longer than "+strconv.Itoa(maxText)+" bytes")
	}
	return s, nil
}

// readShort reads a required string field of at most maxShort bytes.
func readShort(t json.Token, path string) (string, error) {
	s, err := readText(t, path, true)
	if err != nil {
		return "", err
	}
	if len(s) > maxShort {
		return "", refuse(path, "is longer than "+strconv.Itoa(maxShort)+" bytes")
	}
	return s, nil
}

// readNumberText reads a number written as a JSON number (12.5) or a string
// ("12.50"), kept as its exact digits.
func readNumberText(t json.Token, path string) (string, error) {
	switch v := t.(type) {
	case json.Number:
		return string(v), nil
	case string:
		return strings.TrimSpace(v), nil
	}
	return "", refuse(path, "must be a number, found "+kindName(t))
}

func isLeap(y int) bool {
	return (y%4 == 0 && y%100 != 0) || y%400 == 0
}

// checkDate checks a calendar date written YYYY-MM-DD.
func checkDate(s, path string) error {
	bad := refuse(path, quote(s)+" is not a date in YYYY-MM-DD form")
	if len(s) != 10 || s[4] != '-' || s[7] != '-' {
		return bad
	}
	var n [8]int
	for k, i := range []int{0, 1, 2, 3, 5, 6, 8, 9} {
		if s[i] < '0' || s[i] > '9' {
			return bad
		}
		n[k] = int(s[i] - '0')
	}
	year := n[0]*1000 + n[1]*100 + n[2]*10 + n[3]
	month := n[4]*10 + n[5]
	day := n[6]*10 + n[7]
	if year < 1 || month < 1 || month > 12 || day < 1 {
		return bad
	}
	days := 31
	switch month {
	case 2:
		days = 28
		if isLeap(year) {
			days = 29
		}
	case 4, 6, 9, 11:
		days = 30
	}
	if day > days {
		return refuse(path, quote(s)+" is not a real date")
	}
	return nil
}

// readAddress reads an address, which may be one string with line breaks or
// an array of strings.
func (r *reader) readAddress(t json.Token, path string) ([]string, error) {
	var lines []string
	if _, ok := t.(string); ok {
		s, err := readText(t, path, false)
		if err != nil {
			return nil, err
		}
		for _, part := range strings.Split(s, "\n") {
			if part = strings.TrimSpace(part); part != "" {
				lines = append(lines, part)
			}
		}
		return lines, nil
	}
	if d, ok := t.(json.Delim); !ok || d != '[' {
		return nil, refuse(path, "must be a string or an array of strings")
	}
	err := r.array(func(i int, v json.Token) error {
		s, err := readText(v, path+"["+strconv.Itoa(i)+"]", false)
		if err != nil {
			return err
		}
		if s != "" {
			lines = append(lines, s)
		}
		return nil
	})
	return lines, err
}

func (r *reader) readParty(t json.Token, path string) (Party, error) {
	if err := expectDelim(t, '{', path); err != nil {
		return Party{}, err
	}
	var name, email, phone, taxID string
	hasName := false
	var address []string
	err := r.object(path, func(key, p string, v json.Token) error {
		var err error
		switch key {
		case "name":
			name, err = readText(v, p, true)
			hasName = true
		case "address":
			address, err = r.readAddress(v, p)
		case "email":
			email, err = readText(v, p, false)
		case "phone":
			phone, err = readText(v, p, false)
		case "tax_id":
			taxID, err = readText(v, p, false)
		default:
			err = unknownKey(p)
		}
		return err
	})
	if err != nil {
		return Party{}, err
	}
	if !hasName {
		return Party{}, refuse(joinPath(path, "name"), "is required")
	}
	lines := address
	if email != "" {
		lines = append(lines, email)
	}
	if phone != "" {
		lines = append(lines, phone)
	}
	if taxID != "" {
		lines = append(lines, "Tax ID: "+taxID)
	}
	return Party{Name: name, Lines: lines}, nil
}

// item is a line as read, before its price can be parsed: the price's decimal
// places depend on the currency, which may come later in the file.
type item struct {
	line  Line
	price json.Token
}

func (r *reader) readLine(t json.Token, path string) (item, error) {
	if err := expectDelim(t, '{', path); err != nil {
		return item{}, err
	}
	var it item
	hasDesc, hasQty, hasPrice := false, false, false
	err := r.object(path, func(key, p string, v json.Token) error {
		switch key {
		case "description":
			d, err := readText(v, p, true)
			if err != nil {
				return err
			}
			it.line.Description, hasDesc = d, true
		case "quantity":
			text, err := readNumberText(v, p)
			if err != nil {
				return err
			}
			q, err := parseDecimal(text, QtyDigits, p)
			if err != nil {
				return err
			}
			if q == 0 {
				return refuse(p, "must be greater than zero")
			}
			if q > maxQuantity {
				return refuse(p, "is too large")
			}
			it.line.Quantity, hasQty = q, true
		case "unit_price":
			it.price, hasPrice = v, true
			return r.skip(v)
		default:
			return unknownKey(p)
		}
		return nil
	})
	if err != nil {
		return item{}, err
	}
	if !hasDesc {
		return item{}, refuse(joinPath(path, "description"), "is required")
	}
	if !hasQty {
		return item{}, refuse(joinPath(path, "quantity"), "is required")
	}
	if !hasPrice {
		return item{}, refuse(joinPath(path, "unit_price"), "is required")
	}
	return it, nil
}

// finish parses an item's unit price in the invoice currency and fills in its amount.
func (it item) finish(path string, digits int) (Line, error) {
	p := joinPath(path, "unit_price")
	text, err := readNumberText(it.price, p)
	if err != nil {
		return Line{}, err
	}
	price, err := parseDecimal(text, digits, p)
	if err != nil {
		return Line{}, err
	}
	line := it.line
	line.UnitPrice = price
	line.Amount, err = mulDivRound(line.Quantity, price, pow10(QtyDigits), path)
	return line, err
}

func (r *reader) readTax(t json.Token, path string) (*Tax, error) {
	if err := expectDelim(t, '{', path); err != nil {
		return nil, err
	}
	tax := &Tax{Label: "Tax"}
	hasRate := false
	err := r.object(path, func(key, p string, v json.Token) error {
		switch key {
		case "label":
			label, err := readShort(v, p)
			if err != nil {
				return err
			}
			tax.Label = label
		case "rate":
			text, err := readNumberText(v, p)
			if err != nil {
				return err
			}
			rate, err := parseDecimal(text, RateDigits, p)
			if err != nil {
				return err
			}
			if rate > 100*pow10(RateDigits) {
				return refuse(p, "must be a percentage from 0 to 100")
			}
			tax.Rate, hasRate = rate, true
		default:
			return unknownKey(p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if !hasRate {
		return nil, refuse(joinPath(path, "rate"), "is required")
	}
	return tax, nil
}

func checkCurrency(code, path string) error {
	ok := len(code) == 3
	for i := 0; i < len(code); i++ {
		if code[i] < 'A' || code[i] > 'Z' {
			ok = false
		}
	}
	if !ok {
		return refuse(path, quote(code)+" is not a three-letter ISO 4217 code such as USD")
	}
	return nil
}

func (r *reader) readInvoice() (*Invoice, error) {
	root, err := r.token()
	if err != nil {
		return nil, err
	}
	if err := expectDelim(root, '{', "the invoice"); err != nil {
		return nil, err
	}
	inv := &Invoice{PageSize: Letter}
	var items []item
	have := map[string]bool{}
	err = r.object("", func(key, p string, v json.Token) error {
		var err error
		have[key] = true
		switch key {
		case "invoice_number":
			inv.Number, err = readShort(v, p)
		case "issue_date", "due_date":
			var d string
			if d, err = readText(v, p, true); err == nil {
				err = checkDate(d, p)
			}
			if key == "issue_date" {
				inv.IssueDate = d
			} else {
				inv.DueDate = d
			}
		case "currency":
			if inv.Currency, err = readText(v, p, true); err == nil {
				err = checkCurrency(inv.Currency, p)
			}
		case "seller":
			inv.Seller, err = r.readParty(v, p)
		case "buyer":
			inv.Buyer, err = r.readParty(v, p)
		case "items":
			if err = expectDelim(v, '[', p); err != nil {
				return err
			}
			err = r.array(func(i int, e json.Token) error {
				if i >= maxItems {
					return refuse(p, "has more than "+strconv.Itoa(maxItems)+" items")
				}
				it, err := r.readLine(e, "items["+strconv.Itoa(i)+"]")
				items = append(items, it)
				return err
			})
			if err == nil && len(items) == 0 {
				err = refuse(p, "must list at least one item")
			}
		case "tax":
			if v != nil {
				inv.Tax, err = r.readTax(v, p)
			}
		case "notes":
			if v != nil {
				inv.Notes, err = readText(v, p, false)
			}
		case "page_size":
			var s string
			if s, err = readText(v, p, true); err != nil {
				return err
			}
			switch s {
			case "Letter", "letter":
				inv.PageSize = Letter
			case "A4", "a4":
				inv.PageSize = A4
			default:
				err = refuse(p, `must be "Letter" or "A4"`)
			}
		default:
			err = unknownKey(p)
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	if _, err := r.dec.Token(); !errors.Is(err, io.EOF) {
		return nil, r.syntaxError(err)
	}
	for _, key := range []string{"invoice_number", "issue_date", "due_date", "currency", "seller", "buyer", "items"} {
		if !have[key] {
			return nil, refuse(key, "is required")
		}
	}
	// Valid YYYY-MM-DD dates sort as strings.
	if inv.DueDate < inv.IssueDate {
		return nil, refuse("due_date", "is before issue_date")
	}

	digits := CurrencyDigits(inv.Currency)
	for i, it := range items {
		line, err := it.finish("items["+strconv.Itoa(i)+"]", digits)
		if err != nil {
			return nil, err
		}
		inv.Lines = append(inv.Lines, line)
		if inv.Subtotal, err = checkedSum(inv.Subtotal, line.Amount, "items"); err != nil {
			return nil, err
		}
	}
	if inv.Tax != nil {
		if inv.TaxAmount, err = mulDivRound(inv.Subtotal, inv.Tax.Rate, 100*pow10(RateDigits), "tax"); err != nil {
			return nil, err
		}
	}
	if inv.Total, err = checkedSum(inv.Subtotal, inv.TaxAmount, "total"); err != nil {
		return nil, err
	}
	return inv, nil
}
