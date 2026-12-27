package invoice

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

// A strict reader for the PDFs this package writes, used only by tests. It
// fails on a broken header, cross-reference table, page tree or content
// stream, and extracts the text drawn with Tj.

type readback struct {
	pages    int
	texts    []string // each page's text, one string per Tj
	objects  int      // in-use objects checked against the xref table
	mediaBox string
}

func (r readback) text() string { return strings.Join(r.texts, "\n") }

var (
	reXrefHead = regexp.MustCompile(`^xref\n0 (\d+)\n`)
	reRef      = func(key string) *regexp.Regexp { return regexp.MustCompile(key + ` (\d+) 0 R`) }
	reKids     = regexp.MustCompile(`/Kids \[([^\]]*)\]`)
	reCount    = regexp.MustCompile(`/Count (\d+)`)
	reMedia    = regexp.MustCompile(`/MediaBox \[([^\]]*)\]`)
	reLength   = regexp.MustCompile(`^<< /Length (\d+) >>\nstream\n`)
	reTj       = regexp.MustCompile(`\(((?:\\.|[^\\)])*)\) Tj`)
)

func readPDF(data []byte) (readback, error) {
	var r readback
	if !bytes.HasPrefix(data, []byte("%PDF-1.4\n")) {
		return r, fmt.Errorf("bad header")
	}
	if !bytes.HasSuffix(data, []byte("%%EOF\n")) {
		return r, fmt.Errorf("no %%%%EOF at the end")
	}
	sx := bytes.LastIndex(data, []byte("startxref\n"))
	if sx < 0 {
		return r, fmt.Errorf("no startxref")
	}
	xrefAt, err := strconv.Atoi(string(bytes.TrimSuffix(data[sx+10:], []byte("\n%%EOF\n"))))
	if err != nil || xrefAt >= len(data) {
		return r, fmt.Errorf("bad startxref: %v", err)
	}
	m := reXrefHead.FindSubmatch(data[xrefAt:])
	if m == nil {
		return r, fmt.Errorf("startxref does not point at an xref table")
	}
	count, _ := strconv.Atoi(string(m[1]))
	entries := xrefAt + len(m[0])
	if string(data[entries:entries+20]) != "0000000000 65535 f \n" {
		return r, fmt.Errorf("bad free entry")
	}
	objects := map[int][]byte{}
	for n := 1; n < count; n++ {
		e := string(data[entries+20*n : entries+20*n+20])
		if !strings.HasSuffix(e, " 00000 n \n") {
			return r, fmt.Errorf("bad xref entry %d: %q", n, e)
		}
		off, err := strconv.Atoi(e[:10])
		if err != nil || off >= xrefAt {
			return r, fmt.Errorf("bad offset for object %d", n)
		}
		head := fmt.Sprintf("%d 0 obj\n", n)
		if !bytes.HasPrefix(data[off:], []byte(head)) {
			return r, fmt.Errorf("xref entry %d does not point at its object", n)
		}
		body := data[off+len(head):]
		end := bytes.Index(body, []byte("\nendobj\n"))
		if end < 0 {
			return r, fmt.Errorf("object %d has no endobj", n)
		}
		objects[n] = body[:end]
	}
	r.objects = count - 1
	trailer := data[entries+20*count:]
	if !bytes.HasPrefix(trailer, []byte("trailer\n")) || !bytes.Contains(trailer, []byte(fmt.Sprintf("/Size %d", count))) {
		return r, fmt.Errorf("bad trailer")
	}
	ref := func(obj []byte, key string) ([]byte, error) {
		m := reRef(key).FindSubmatch(obj)
		if m == nil {
			return nil, fmt.Errorf("no %s in %q", key, obj)
		}
		n, _ := strconv.Atoi(string(m[1]))
		o, ok := objects[n]
		if !ok {
			return nil, fmt.Errorf("%s points at missing object %d", key, n)
		}
		return o, nil
	}
	catalog, err := ref(trailer, "/Root")
	if err != nil {
		return r, err
	}
	tree, err := ref(catalog, "/Pages")
	if err != nil {
		return r, err
	}
	kids := strings.Fields(string(reKids.FindSubmatch(tree)[1]))
	r.pages, _ = strconv.Atoi(string(reCount.FindSubmatch(tree)[1]))
	if len(kids) != 3*r.pages {
		return r, fmt.Errorf("/Count %d but %d kids", r.pages, len(kids)/3)
	}
	for i := 0; i < r.pages; i++ {
		n, _ := strconv.Atoi(kids[3*i])
		pg := objects[n]
		if !bytes.Contains(pg, []byte("/Type /Page ")) || !bytes.Contains(pg, []byte("/Parent 2 0 R")) {
			return r, fmt.Errorf("page %d is not a page: %q", i+1, pg)
		}
		r.mediaBox = string(reMedia.FindSubmatch(pg)[1])
		content, err := ref(pg, "/Contents")
		if err != nil {
			return r, err
		}
		lm := reLength.FindSubmatch(content)
		if lm == nil {
			return r, fmt.Errorf("page %d contents are not a stream", i+1)
		}
		length, _ := strconv.Atoi(string(lm[1]))
		stream := content[len(lm[0]):]
		if len(stream) != length+len("\nendstream") || !bytes.HasSuffix(stream, []byte("\nendstream")) {
			return r, fmt.Errorf("page %d stream /Length %d does not match", i+1, length)
		}
		r.texts = append(r.texts, extractText(stream[:length]))
	}
	return r, nil
}

// extractText returns the strings drawn with Tj, one per line, as UTF-8.
func extractText(ops []byte) string {
	decode := map[byte]rune{}
	for r, b := range winAnsiExtra {
		decode[b] = r
	}
	var lines []string
	for _, m := range reTj.FindAllSubmatch(ops, -1) {
		var sb strings.Builder
		s := m[1]
		for i := 0; i < len(s); i++ {
			b := s[i]
			if b == '\\' {
				i++
				if s[i] >= '0' && s[i] <= '7' {
					v, _ := strconv.ParseUint(string(s[i:i+3]), 8, 8)
					b = byte(v)
					i += 2
				} else {
					b = s[i]
				}
			}
			if r, ok := decode[b]; ok {
				sb.WriteRune(r)
			} else {
				sb.WriteRune(rune(b))
			}
		}
		lines = append(lines, sb.String())
	}
	return strings.Join(lines, "\n")
}
