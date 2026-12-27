package invoice

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadFixture(t *testing.T, path string) *Invoice {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	inv, err := Parse(src)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return inv
}

// refusal returns the error message for invalid JSON, or "" when it parsed.
func refusal(src string) string {
	if _, err := Parse([]byte(src)); err != nil {
		return err.Error()
	}
	return ""
}

func refusalOf(t *testing.T, path string) string {
	t.Helper()
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return refusal(string(src))
}

func TestBasicInvoiceTotalsMatchAHandCalculation(t *testing.T) {
	inv := loadFixture(t, "fixtures/basic.json")
	if inv.Number != "INV-1001" || len(inv.Lines) != 3 {
		t.Fatalf("number %q, %d lines", inv.Number, len(inv.Lines))
	}
	// 1 x 2,500.00 / 12 x 19.99 / 7.5 x 150.00
	for i, want := range []uint64{250000, 23988, 112500} {
		if inv.Lines[i].Amount != want {
			t.Errorf("line %d amount = %d; want %d", i, inv.Lines[i].Amount, want)
		}
	}
	if inv.Lines[2].Quantity != 7500 {
		t.Errorf("quantity = %d; want 7500", inv.Lines[2].Quantity)
	}
	// 8.25% of 3,864.88 is 318.8526
	if inv.Subtotal != 386488 || inv.TaxAmount != 31885 || inv.Total != 418373 {
		t.Errorf("totals = %d, %d, %d", inv.Subtotal, inv.TaxAmount, inv.Total)
	}
	if inv.Tax == nil || inv.Tax.Label != "Sales tax" || inv.Tax.Rate != 8250 {
		t.Errorf("tax = %+v", inv.Tax)
	}
	if len(inv.Buyer.Lines) != 3 {
		t.Errorf("buyer lines = %q", inv.Buyer.Lines)
	}
	if inv.Seller.Lines[3] != "Tax ID: 12-3456789" {
		t.Errorf("seller lines = %q", inv.Seller.Lines)
	}
	if inv.PageSize != Letter {
		t.Errorf("page size = %v; want Letter", inv.PageSize)
	}
}

func TestLineAmountsRoundHalfUpAndTaxIsOptional(t *testing.T) {
	inv := loadFixture(t, "fixtures/eur_no_tax.json")
	if inv.Lines[0].Amount != 15000 {
		t.Errorf("line 0 = %d; want 15000", inv.Lines[0].Amount)
	}
	// 2.25 x 45.50 is 102.375
	if inv.Lines[1].Amount != 10238 {
		t.Errorf("line 1 = %d; want 10238", inv.Lines[1].Amount)
	}
	if inv.Tax != nil || inv.TaxAmount != 0 || inv.Total != 25238 {
		t.Errorf("tax %+v, tax amount %d, total %d", inv.Tax, inv.TaxAmount, inv.Total)
	}
	if inv.PageSize != A4 {
		t.Errorf("page size = %v; want A4", inv.PageSize)
	}
}

func TestZeroDecimalCurrenciesTotalInWholeUnits(t *testing.T) {
	inv := loadFixture(t, "fixtures/jpy.json")
	// 10% of 99,999 is 9,999.9
	if inv.Subtotal != 99999 || inv.TaxAmount != 10000 || inv.Total != 109999 {
		t.Errorf("totals = %d, %d, %d", inv.Subtotal, inv.TaxAmount, inv.Total)
	}
}

func TestSixtyItemsTotalCorrectly(t *testing.T) {
	inv := loadFixture(t, "fixtures/many_items.json")
	if len(inv.Lines) != 60 || inv.Subtotal != 60000 || inv.TaxAmount != 3000 || inv.Total != 63000 {
		t.Errorf("%d lines, totals = %d, %d, %d", len(inv.Lines), inv.Subtotal, inv.TaxAmount, inv.Total)
	}
	if inv.Tax.Label != "Tax" {
		t.Errorf("default tax label = %q; want Tax", inv.Tax.Label)
	}
}

func TestInvalidFixturesAreRefusedWithTheFieldNamed(t *testing.T) {
	want := map[string]string{
		"malformed_json":    "invalid JSON: unexpected end of JSON input at line 2, column 1",
		"missing_buyer":     "buyer: is required",
		"bad_date":          `due_date: "2026-02-30" is not a real date`,
		"due_before_issue":  "due_date: is before issue_date",
		"bad_currency":      `currency: "usd" is not a three-letter ISO 4217 code such as USD`,
		"empty_items":       "items: must list at least one item",
		"negative_quantity": `items[0].quantity: "-1" is not a plain decimal number`,
		"zero_quantity":     "items[0].quantity: must be greater than zero",
		"fractional_yen":    `items[0].unit_price: "10.5" has too many decimal places (allowed: no decimal places)`,
		"unknown_field":     "tax_rate: is not a known field",
		"price_as_text":     `items[0].unit_price: "ten" is not a plain decimal number`,
		"tax_over_100":      "tax.rate: must be a percentage from 0 to 100",
	}
	files, _ := filepath.Glob("fixtures/invalid/*.json")
	if len(files) != len(want) {
		t.Errorf("%d invalid fixtures; want %d", len(files), len(want))
	}
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".json")
		if got := refusalOf(t, f); got != want[name] {
			t.Errorf("%s: got %q; want %q", name, got, want[name])
		}
	}
}

func TestDuplicateKeysAndWrongTypesAreRefused(t *testing.T) {
	cases := map[string]string{
		`{"invoice_number": "A", "invoice_number": "B"}`: "invoice_number: appears more than once",
		`{"invoice_number": 7}`:                          "invoice_number: must be a string, found a number",
		`[1, 2]`:                                         "the invoice: must be an object, found an array",
		`{"seller": {"name": "A", "name": "B"}}`:         "seller.name: appears more than once",
		`{"seller": {"name": "A", "fax": "1"}}`:          "seller.fax: is not a known field",
		`{"seller": {}}`:                                 "seller.name: is required",
		`{"seller": {"name": "  "}}`:                     "seller.name: must not be empty",
		`{"seller": {"name": "A", "address": 5}}`:        "seller.address: must be a string or an array of strings",
		`{"seller": {"name": "A", "address": ["x", 5]}}`: "seller.address[1]: must be a string, found a number",
		`{"items": {}}`:                                  "items: must be an array, found an object",
		`{"items": [{"description": "a", "quantity": 1, "unit_price": 1, "sku": 2}]}`:       "items[0].sku: is not a known field",
		`{"items": [{"quantity": 1, "unit_price": 1}]}`:                                     "items[0].description: is required",
		`{"items": [{"description": "a", "unit_price": 1}]}`:                                "items[0].quantity: is required",
		`{"items": [{"description": "a", "quantity": 1}]}`:                                  "items[0].unit_price: is required",
		`{"items": [{"description": "a", "quantity": true, "unit_price": 1}]}`:              "items[0].quantity: must be a number, found a boolean",
		`{"items": [{"description": "a", "quantity": 1000000000000.001, "unit_price": 1}]}`: "items[0].quantity: is too large",
		`{"tax": {"label": "VAT"}}`:                                                         "tax.rate: is required",
		`{"tax": {"rate": 5, "compound": true}}`:                                            "tax.compound: is not a known field",
		`{"tax": {"rate": 5, "label": ""}}`:                                                 "tax.label: must not be empty",
		`{"tax": {"rate": "5.0001"}}`:                                                       `tax.rate: "5.0001" has too many decimal places (allowed: at most 3 decimal places)`,
		`{"tax": []}`:                                                                       "tax: must be an object, found an array",
		`{"notes": 1}`:                                                                      "notes: must be a string, found a number",
		`{"page_size": "Legal"}`:                                                            `page_size: must be "Letter" or "A4"`,
		`{"invoice_number": null}`:                                                          "invoice_number: must be a string, found null",
		`{"invoice_number": "` + strings.Repeat("x", 41) + `"}`:                             "invoice_number: is longer than 40 bytes",
		`{"notes": "` + strings.Repeat("x", 2001) + `"}`:                                    "notes: is longer than 2000 bytes",
		`{} {}`:         "invalid JSON: invalid character '{' after top-level value at line 1, column 4",
		``:              "invalid JSON: unexpected end of JSON input at line 1, column 1",
		"{\n  \"a\" 1}": "invalid JSON: invalid character '1' after object key at line 2, column 7",
	}
	for src, want := range cases {
		if got := refusal(src); got != want {
			t.Errorf("%.60s: got %q; want %q", src, got, want)
		}
	}
}

// valid is a complete invoice that tests change one field of.
const valid = `{
  "invoice_number": "T-1",
  "issue_date": "2026-01-01",
  "due_date": "2026-01-31",
  "currency": "USD",
  "seller": { "name": "Seller" },
  "buyer": { "name": "Buyer" },
  "items": [{ "description": "Widget", "quantity": 3, "unit_price": "0.99" }],
  "tax": { "rate": 10 }
}`

func TestFieldsCanComeInAnyOrderAndNullsAreOptional(t *testing.T) {
	// The currency comes after the items, so prices are parsed once it's known.
	src := `{"items": [{"unit_price": "1.5", "quantity": "2", "description": "x"}],
		"tax": null, "notes": null, "page_size": "a4", "buyer": {"name": "B", "address": "  \n a \n\n b "},
		"seller": {"name": "S", "phone": "555"}, "due_date": "2026-01-01", "issue_date": "2026-01-01",
		"invoice_number": " N ", "currency": "JPY"}`
	_, err := Parse([]byte(src))
	if err == nil || err.Error() != `items[0].unit_price: "1.5" has too many decimal places (allowed: no decimal places)` {
		t.Fatalf("error = %v", err)
	}
	inv, err := Parse([]byte(strings.Replace(src, `"1.5"`, `"15"`, 1)))
	if err != nil {
		t.Fatal(err)
	}
	if inv.Total != 30 || inv.Tax != nil || inv.Notes != "" || inv.PageSize != A4 || inv.Number != "N" {
		t.Errorf("invoice = %+v", inv)
	}
	if strings.Join(inv.Buyer.Lines, "|") != "a|b" || strings.Join(inv.Seller.Lines, "|") != "555" {
		t.Errorf("buyer %q seller %q", inv.Buyer.Lines, inv.Seller.Lines)
	}
}

func TestSmallInvoiceTotals(t *testing.T) {
	inv, err := Parse([]byte(valid))
	if err != nil {
		t.Fatal(err)
	}
	// 3 x 0.99 = 2.97; 10% tax = 0.297 -> 0.30; total 3.27
	if inv.Subtotal != 297 || inv.TaxAmount != 30 || inv.Total != 327 {
		t.Errorf("totals = %d, %d, %d", inv.Subtotal, inv.TaxAmount, inv.Total)
	}
}

func TestItemLimitAndAmountOverflow(t *testing.T) {
	items := strings.Repeat(`{"description": "x", "quantity": 1, "unit_price": 1},`, 1001)
	src := strings.Replace(valid, `[{ "description": "Widget", "quantity": 3, "unit_price": "0.99" }]`, "["+strings.TrimSuffix(items, ",")+"]", 1)
	if got := refusal(src); got != "items: has more than 1000 items" {
		t.Errorf("1001 items: %q", got)
	}
	big := `{ "description": "x", "quantity": 999999999, "unit_price": "999999999999999.99" }`
	src = strings.Replace(valid, `{ "description": "Widget", "quantity": 3, "unit_price": "0.99" }`, big, 1)
	if got := refusal(src); got != "items[0]: amount is too large" {
		t.Errorf("overflow: %q", got)
	}
}

func TestDatesAreCheckedAgainstTheCalendar(t *testing.T) {
	for d, ok := range map[string]bool{
		"2024-02-29": true,
		"2023-02-29": false,
		"1900-02-29": false,
		"2000-02-29": true,
		"2026-04-30": true,
		"2026-04-31": false,
		"2026-13-01": false,
		"2026-00-10": false,
		"2026-01-00": false,
		"0000-01-01": false,
		"2026-1-01":  false,
		"26-01-2026": false,
		"2026/01/01": false,
		"2026-0a-01": false,
	} {
		if err := checkDate(d, "d"); (err == nil) != ok {
			t.Errorf("checkDate(%q) = %v; want ok=%v", d, err, ok)
		}
	}
}
