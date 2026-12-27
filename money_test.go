package invoice

import (
	"math"
	"strings"
	"testing"
)

func TestDecimalsParseExactlyIntoMinorUnits(t *testing.T) {
	cases := []struct {
		text   string
		digits int
		want   uint64
	}{
		{"12", 2, 1200},
		{"12.5", 2, 1250},
		{"0.07", 2, 7},
		{"1.125", 3, 1125},
		{"1000", 0, 1000},
		{"999999999999999.99", 2, 99999999999999999},
	}
	for _, c := range cases {
		got, err := parseDecimal(c.text, c.digits, "p")
		if err != nil || got != c.want {
			t.Errorf("parseDecimal(%q, %d) = %d, %v; want %d", c.text, c.digits, got, err, c.want)
		}
	}
}

func TestDecimalsWithExtraPlacesOrOddSyntaxAreRefused(t *testing.T) {
	cases := []struct {
		text   string
		digits int
		msg    string
	}{
		{"0.125", 2, `p: "0.125" has too many decimal places (allowed: at most 2 decimal places)`},
		{"5.5", 0, `p: "5.5" has too many decimal places (allowed: no decimal places)`},
		{"-1", 2, `p: "-1" is not a plain decimal number`},
		{"1e3", 2, `p: "1e3" is not a plain decimal number`},
		{".5", 2, `p: ".5" is not a plain decimal number`},
		{"5.", 2, `p: "5." is not a plain decimal number`},
		{"1.2.3", 2, `p: "1.2.3" is not a plain decimal number`},
		{"1 000", 2, `p: "1 000" is not a plain decimal number`},
		{"", 2, "p: must be a number"},
		{"9999999999999999", 2, `p: "9999999999999999" is too large`},
	}
	for _, c := range cases {
		_, err := parseDecimal(c.text, c.digits, "p")
		if err == nil || err.Error() != c.msg {
			t.Errorf("parseDecimal(%q, %d) error = %v; want %q", c.text, c.digits, err, c.msg)
		}
	}
}

func TestRefusalsNameTheField(t *testing.T) {
	_, err := parseDecimal("abc", 2, "items[0].unit_price")
	if err == nil || !strings.HasPrefix(err.Error(), "items[0].unit_price: ") {
		t.Fatalf("error = %v; want it to name items[0].unit_price", err)
	}
}

func TestRoundingIsHalfUpOnTheExactProduct(t *testing.T) {
	// 1.5 x 0.33 = 0.495 -> 0.50
	if got, _ := mulDivRound(1500, 33, 1000, "p"); got != 50 {
		t.Errorf("1.5 x 0.33 = %d; want 50", got)
	}
	// 1.4 x 0.33 = 0.462 -> 0.46
	if got, _ := mulDivRound(1400, 33, 1000, "p"); got != 46 {
		t.Errorf("1.4 x 0.33 = %d; want 46", got)
	}
	// 0.5 x 0.01 = 0.005 -> 0.01, exactly half rounds up.
	if got, _ := mulDivRound(500, 1, 1000, "p"); got != 1 {
		t.Errorf("0.5 x 0.01 = %d; want 1", got)
	}
	// 0.499 x 0.01 = 0.00499 -> 0.00
	if got, _ := mulDivRound(499, 1, 1000, "p"); got != 0 {
		t.Errorf("0.499 x 0.01 = %d; want 0", got)
	}
	if _, err := mulDivRound(math.MaxUint64, 2, 1, "p"); err == nil || err.Error() != "p: amount is too large" {
		t.Errorf("overflow error = %v", err)
	}
	if _, err := checkedSum(math.MaxUint64, 1, "items"); err == nil || err.Error() != "items: amount is too large" {
		t.Errorf("sum overflow error = %v", err)
	}
}

func TestAmountsFormatWithSeparatorsAndCurrencyDigits(t *testing.T) {
	cases := []struct{ got, want string }{
		{FormatFixed(0, 2), "0.00"},
		{FormatFixed(5, 2), "0.05"},
		{FormatFixed(123456789, 2), "1,234,567.89"},
		{FormatFixed(100000, 0), "100,000"},
		{FormatFixed(999, 0), "999"},
		{FormatFixed(1500, 3), "1.500"},
		{FormatTrimmed(1500, 3), "1.5"},
		{FormatTrimmed(2000, 3), "2"},
		{FormatTrimmed(125, 3), "0.125"},
		{FormatTrimmed(1000000000, 3), "1,000,000"},
		{FormatMoney(1234550, "USD"), "USD 12,345.50"},
		{FormatMoney(1200, "JPY"), "JPY 1,200"},
		{FormatMoney(1500, "KWD"), "KWD 1.500"},
	}
	for _, c := range cases {
		if c.got != c.want {
			t.Errorf("got %q; want %q", c.got, c.want)
		}
	}
}

func TestCurrencyDigits(t *testing.T) {
	for code, want := range map[string]int{"USD": 2, "EUR": 2, "JPY": 0, "KRW": 0, "KWD": 3, "BHD": 3, "XYZ": 2} {
		if got := CurrencyDigits(code); got != want {
			t.Errorf("CurrencyDigits(%s) = %d; want %d", code, got, want)
		}
	}
}
