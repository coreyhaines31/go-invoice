package invoice

import (
	"math/bits"
	"strconv"
	"strings"
)

// Exact decimal arithmetic for invoice amounts. Every amount is an integer
// count of a currency's minor unit (cents for USD), so no value goes through
// floating point.

// InvalidInput says why a piece of invoice data was refused. Path names the
// field, such as "items[2].quantity".
type InvalidInput struct {
	Path string
	Msg  string
}

func (e *InvalidInput) Error() string {
	if e.Path == "" {
		return e.Msg
	}
	return e.Path + ": " + e.Msg
}

func refuse(path, msg string) *InvalidInput {
	return &InvalidInput{Path: path, Msg: msg}
}

// QtyDigits is the number of decimal places kept for quantities: 1.5 hours is 1500.
const QtyDigits = 3

// RateDigits is the number of decimal places kept for tax rates, which are
// percentages: 8.25% is 8250.
const RateDigits = 3

// ISO 4217 currencies whose minor unit is not 1/100.
var (
	zeroDecimal  = []string{"BIF", "CLP", "DJF", "GNF", "ISK", "JPY", "KMF", "KRW", "PYG", "RWF", "UGX", "UYI", "VND", "VUV", "XAF", "XOF"}
	threeDecimal = []string{"BHD", "IQD", "JOD", "KWD", "LYD", "OMR", "TND"}
)

// CurrencyDigits reports how many decimal places a currency's minor unit has.
func CurrencyDigits(code string) int {
	for _, c := range zeroDecimal {
		if c == code {
			return 0
		}
	}
	for _, c := range threeDecimal {
		if c == code {
			return 3
		}
	}
	return 2
}

// quote wraps text in double quotes for an error message.
func quote(text string) string {
	return "\"" + text + "\""
}

func pow10(n int) uint64 {
	v := uint64(1)
	for i := 0; i < n; i++ {
		v *= 10
	}
	return v
}

// parseDecimal parses a plain non-negative decimal such as "12", "12.5" or
// "0.125" into an integer scaled by 10^digits. Signs, exponents and more than
// digits fractional digits are refused, so a price never silently loses a
// fraction of a cent.
func parseDecimal(text string, digits int, path string) (uint64, error) {
	if text == "" {
		return 0, refuse(path, "must be a number")
	}
	notPlain := refuse(path, quote(text)+" is not a plain decimal number")
	var whole, frac uint64
	intLen, fracLen := 0, 0
	seenDot := false
	for i := 0; i < len(text); i++ {
		b := text[i]
		switch {
		case b == '.':
			if seenDot || intLen == 0 {
				return 0, notPlain
			}
			seenDot = true
		case b >= '0' && b <= '9':
			d := uint64(b - '0')
			if seenDot {
				fracLen++
				if fracLen > digits {
					what := "at most " + strconv.Itoa(digits) + " decimal places"
					if digits == 0 {
						what = "no decimal places"
					}
					return 0, refuse(path, quote(text)+" has too many decimal places (allowed: "+what+")")
				}
				frac = frac*10 + d
			} else {
				intLen++
				if intLen > 15 {
					return 0, refuse(path, quote(text)+" is too large")
				}
				whole = whole*10 + d
			}
		default:
			return 0, notPlain
		}
	}
	if seenDot && fracLen == 0 {
		return 0, notPlain
	}
	hi, scaled := bits.Mul64(whole, pow10(digits))
	if hi != 0 {
		return 0, refuse(path, quote(text)+" is too large")
	}
	return scaled + frac*pow10(digits-fracLen), nil
}

// mulDivRound returns a*b/div rounded half up, failing instead of overflowing.
func mulDivRound(a, b, div uint64, path string) (uint64, error) {
	hi, product := bits.Mul64(a, b)
	if hi != 0 {
		return 0, refuse(path, "amount is too large")
	}
	q := product / div
	if product%div*2 >= div {
		q++
	}
	return q, nil
}

func checkedSum(a, b uint64, path string) (uint64, error) {
	sum, carry := bits.Add64(a, b, 0)
	if carry != 0 {
		return 0, refuse(path, "amount is too large")
	}
	return sum, nil
}

// FormatFixed formats a scaled integer with thousands separators and exactly
// digits decimals: FormatFixed(123456, 2) is "1,234.56".
func FormatFixed(value uint64, digits int) string {
	scale := pow10(digits)
	w := strconv.FormatUint(value/scale, 10)
	var out strings.Builder
	for i := 0; i < len(w); i++ {
		if i > 0 && (len(w)-i)%3 == 0 {
			out.WriteByte(',')
		}
		out.WriteByte(w[i])
	}
	if digits > 0 {
		f := strconv.FormatUint(value%scale, 10)
		out.WriteByte('.')
		out.WriteString(strings.Repeat("0", digits-len(f)))
		out.WriteString(f)
	}
	return out.String()
}

// FormatTrimmed formats a scaled integer with only the decimals it needs: a
// quantity of 1500 thousandths is "1.5", 2000 is "2".
func FormatTrimmed(value uint64, digits int) string {
	s := FormatFixed(value, digits)
	if digits == 0 {
		return s
	}
	s = strings.TrimRight(s, "0")
	return strings.TrimSuffix(s, ".")
}

// FormatMoney formats an amount with its currency code, such as "USD 1,234.50".
func FormatMoney(minor uint64, currency string) string {
	return currency + " " + FormatFixed(minor, CurrencyDigits(currency))
}
