# go-invoice

`go-invoice` turns an invoice written as JSON into a clean, printable PDF. It's one small binary written in Go with only the standard library. It calculates line totals, subtotal, tax and total in exact decimal arithmetic, and refuses invalid input with a non-zero exit status and a message that names the bad field.

This is the Go version of [blood-invoice](https://github.com/coreyhaines31/blood-invoice). It takes the same input, prints the same totals and messages, and uses the same exit codes and page layout. There's also a Rust version, [`rust-invoice`](https://github.com/coreyhaines31/rust-invoice).

It doesn't use a browser, a network connection, an account or any hosted service. The PDF uses the standard Helvetica fonts that every PDF reader has, so nothing is embedded or fetched, and the same JSON always gives the same PDF bytes.

![A rendered sample invoice](docs/sample-invoice.png)

## Build

You need Go 1.24 or newer. CI tests Go 1.24 through 1.27 on Linux.

```sh
git clone https://github.com/coreyhaines31/go-invoice && cd go-invoice
go test ./...                              # unit and end-to-end tests
go build -o build/go-invoice ./cmd/go-invoice
```

Or install the command straight into `$(go env GOPATH)/bin`:

```sh
go install github.com/coreyhaines31/go-invoice/cmd/go-invoice@latest
```

## Dependencies

None outside the Go standard library. `go.mod` has no `require` lines.

The optional end-to-end script, `tests/e2e.sh`, also needs `qpdf` and `poppler-utils` (`pdftotext`, `pdfinfo`) to check the PDFs with outside tools.

## Run

```sh
build/go-invoice fixtures/basic.json invoice.pdf
# wrote invoice.pdf
# invoice INV-1001: 3 items, subtotal USD 3,864.88, tax USD 318.85, total USD 4,183.73

build/go-invoice --check fixtures/basic.json   # validate and print totals, write nothing
# invoice INV-1001: 3 items, subtotal USD 3,864.88, tax USD 318.85, total USD 4,183.73

build/go-invoice fixtures/invalid/zero_quantity.json out.pdf
# error: fixtures/invalid/zero_quantity.json: items[0].quantity: must be greater than zero

build/go-invoice --help
```

| Exit status | Meaning |
|---|---|
| 0 | Success |
| 1 | Invalid invoice: malformed JSON, a missing or unknown field, a bad value. Nothing is written. |
| 2 | Usage error, including an output path that names the input file |
| 3 | The input couldn't be read or the output couldn't be written |

Errors go to stderr, such as `error: in.json: items[1].quantity: must be greater than zero` or `error: cannot read missing.json: no such file`. The PDF is written to a temporary file next to the output and renamed into place, so a failed run never leaves a half-written file.

### As a Go package

The module root is the `invoice` package, so other Go programs can validate and render invoices without the command:

```go
import invoice "github.com/coreyhaines31/go-invoice"

inv, err := invoice.Parse(jsonBytes) // err is an *invoice.InvalidInput naming the field
if err != nil {
	return err
}
fmt.Println(invoice.FormatMoney(inv.Total, inv.Currency)) // USD 4,183.73
pdf := invoice.RenderPDF(inv)                              // the PDF file's bytes
```

## Input format

```json
{
  "invoice_number": "INV-1001",
  "issue_date": "2026-12-01",
  "due_date": "2026-12-31",
  "currency": "USD",
  "seller": {
    "name": "Northwind Studio LLC",
    "address": ["100 Market Street, Suite 4", "San Francisco, CA 94105"],
    "email": "billing@northwind.example",
    "tax_id": "12-3456789"
  },
  "buyer": { "name": "Contoso Coffee Co.", "address": "22 Bean Avenue\nPortland, OR 97201" },
  "items": [
    { "description": "Website redesign", "quantity": 1, "unit_price": 2500.00 },
    { "description": "Consulting hours", "quantity": 7.5, "unit_price": "150" }
  ],
  "tax": { "label": "Sales tax", "rate": 8.25 },
  "notes": "Payment by bank transfer within 30 days.",
  "page_size": "Letter"
}
```

| Field | Required | Rules |
|---|---|---|
| `invoice_number` | yes | Up to 40 bytes |
| `issue_date`, `due_date` | yes | Real calendar dates as `YYYY-MM-DD`; the due date can't be before the issue date |
| `currency` | yes | Three capital letters (ISO 4217). Sets the decimal places: 2 for most, 0 for JPY, KRW and others, 3 for KWD, BHD and others |
| `seller`, `buyer` | yes | `name` is required. Optional `address` (string with line breaks, or array of lines), `email`, `phone`, `tax_id` |
| `items` | yes | 1 to 1,000 items, each with `description`, `quantity` (above zero, up to 3 decimal places) and `unit_price` (zero or more, no more decimal places than the currency has) |
| `tax` | no | `rate` is a percentage from 0 to 100 with up to 3 decimal places; `label` defaults to `Tax` |
| `notes` | no | Free text; line breaks are kept |
| `page_size` | no | `Letter` (default) or `A4` |

Numbers can be JSON numbers or strings (`12.5` or `"12.50"`). They're read from their exact digits, never through floating point. Unknown fields and repeated keys are refused, so a typo like `tax_rate` fails loudly instead of being ignored. Text fields are trimmed, and fields can come in any order.

### How totals are calculated

1. Each line amount is quantity × unit price, rounded half up to the currency's minor unit.
2. The subtotal is the sum of the rounded line amounts.
3. Tax is subtotal × rate, rounded half up.
4. The total is subtotal + tax.

## Tests

- `go test ./...` runs everything; CI runs it with `-race`. The unit tests check parsing and rounding against hand-computed totals and refuse every file in `fixtures/invalid/` with its exact message. They read every rendered PDF back with a strict reader in the tests that checks the header, that each cross-reference offset points at its object, the page tree and each content stream's length, then confirm the totals appear in the page text. Other tests check page breaks, that the notes heading stays with the notes, A4 and Letter media boxes, WinAnsi encoding, text wrapping, that different invoices give different files, and that the same invoice gives identical bytes.
- The command's tests run it against temporary directories for every exit code, including a missing input, a directory as input, a missing output directory, an output path that's a directory and a closed stdout. The end-to-end tests run the real command in a child process on every fixture and, when `qpdf` and `poppler-utils` are installed, validate each PDF with `qpdf --check`, count its pages with `pdfinfo` and read its text with `pdftotext`.
- `tests/e2e.sh build/go-invoice` runs the same outside-tool checks against a built binary.

All tests use the local files in `fixtures/` and temporary directories. None open a network connection or listen on a port.

CI (`.github/workflows/ci.yml`) runs on every push and pull request with Go 1.24, 1.25, 1.26 and 1.27: `gofmt`, `go vet ./...`, `go test -race ./...`, `go build ./...` and the end-to-end script. It uses no secrets.

## Limits of v1

- **PDF only.** There's no HTML, PNG or e-mail output, and no HTTP server; it's a command-line renderer.
- **Text is WinAnsi only.** English and most Western European text prints correctly (é, ü, ß, €, curly quotes). Characters outside Windows-1252, such as CJK, Cyrillic, Greek or emoji, print as `?`. Fixing that needs an embedded Unicode font.
- **One tax rate on the whole invoice.** There are no per-line tax rates, compound taxes, discounts, credits, negative lines, shipping lines or partial payments.
- **No branding.** There's no logo, color theme or custom font, and the layout is fixed.
- **No currency symbols.** Amounts show the ISO code, such as `USD 1,234.50`, with comma thousands separators and a period for decimals, whatever the locale.
- **Widths outside ASCII are estimates.** Accented letters use approximate widths when wrapping text, so a line of accented capitals can sit slightly off.
- **Limits on size:** up to 1,000 items, 2,000 bytes per text field, quantities up to one billion, and amounts that fit in 64-bit integers.
- **JSON error messages come from Go.** Malformed JSON is reported with Go's `encoding/json` wording plus a line and column, so the wording differs from blood-invoice for that one case.
- **Plain output.** The PDF is uncompressed PDF 1.4 with no PDF/A conformance, tagging for screen readers, signatures or e-invoicing formats such as Factur-X or UBL.

## License

MIT. See [LICENSE](LICENSE).

## Related

If you want a full invoicing app rather than a command-line renderer, [Invoice Command](https://invoicecommand.com/) is a free, open-source invoicing app with PDF export.

## Other Go primitives

Other small open-source tools in the same set of Go primitives:

- [go-analytics](https://github.com/coreyhaines31/go-analytics): a small self-hosted collector for pageviews and custom events
- [go-seo-crawler](https://github.com/coreyhaines31/go-seo-crawler): crawls a site and reports SEO problems
- [go-forms](https://github.com/coreyhaines31/go-forms): a single-binary endpoint that stores HTML form submissions
- [go-links](https://github.com/coreyhaines31/go-links): a short-link and UTM redirector with click reports
- [go-email-verifier](https://github.com/coreyhaines31/go-email-verifier): checks whether an email address can receive mail
- [go-sitemap](https://github.com/coreyhaines31/go-sitemap): checks sitemaps and robots.txt, and generates sitemaps
- [go-structured-data](https://github.com/coreyhaines31/go-structured-data): checks a page's JSON-LD structured data
- [go-og-image](https://github.com/coreyhaines31/go-og-image): writes 1200x630 Open Graph PNG images
- [go-link-preview](https://github.com/coreyhaines31/go-link-preview): reads a page's title, description, and Open Graph and Twitter tags
- [go-uptime](https://github.com/coreyhaines31/go-uptime): checks a site's status, response time, and TLS certificate expiry
- [go-webhooks](https://github.com/coreyhaines31/go-webhooks): stores incoming webhooks and forwards them with retries
- [go-email-auth](https://github.com/coreyhaines31/go-email-auth): checks a domain's SPF, DMARC, and DKIM records
- [go-llms-txt](https://github.com/coreyhaines31/go-llms-txt): checks that a site's llms.txt exists and has the usual shape
