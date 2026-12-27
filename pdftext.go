package invoice

// Text for the PDF's two built-in fonts, Helvetica and Helvetica-Bold. These
// are among the 14 standard fonts every PDF reader has, so the file embeds no
// font. Text is encoded as WinAnsi (Windows-1252), which covers English and
// most Western European text; other characters print as "?".

// Font is one of the two built-in fonts.
type Font int

const (
	Regular Font = iota
	Bold
)

// Advance widths in 1/1000 em for bytes 32 to 126, from Adobe's Helvetica AFM.
var helvetica = [95]uint16{
	278, 278, 355, 556, 556, 889, 667, 191, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 278, 278, 584, 584, 584, 556,
	1015, 667, 667, 722, 722, 667, 611, 778, 722, 278, 500, 667, 556, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 278, 278, 278, 469, 556,
	333, 556, 556, 500, 556, 556, 278, 556, 556, 222, 222, 500, 222, 833, 556, 556,
	556, 556, 333, 500, 278, 556, 500, 722, 500, 500, 500, 334, 260, 334, 584,
}

// The same for Helvetica-Bold.
var helveticaBold = [95]uint16{
	278, 333, 474, 556, 556, 889, 722, 238, 333, 333, 389, 584, 278, 333, 278, 278,
	556, 556, 556, 556, 556, 556, 556, 556, 556, 556, 333, 333, 584, 584, 584, 611,
	975, 722, 722, 722, 722, 667, 611, 778, 722, 278, 556, 722, 611, 833, 722, 778,
	667, 778, 722, 667, 611, 722, 667, 944, 667, 667, 611, 333, 278, 333, 584, 556,
	333, 556, 611, 556, 611, 556, 333, 611, 611, 278, 278, 556, 278, 889, 611, 611,
	611, 611, 389, 556, 333, 611, 556, 778, 556, 556, 500, 389, 280, 389, 584,
}

// Unicode code points that WinAnsi places in 0x80 to 0x9F.
var winAnsiExtra = map[rune]byte{
	0x20AC: 0x80, 0x201A: 0x82, 0x0192: 0x83, 0x201E: 0x84, 0x2026: 0x85,
	0x2020: 0x86, 0x2021: 0x87, 0x02C6: 0x88, 0x2030: 0x89, 0x0160: 0x8A,
	0x2039: 0x8B, 0x0152: 0x8C, 0x017D: 0x8E, 0x2018: 0x91, 0x2019: 0x92,
	0x201C: 0x93, 0x201D: 0x94, 0x2022: 0x95, 0x2013: 0x96, 0x2014: 0x97,
	0x02DC: 0x98, 0x2122: 0x99, 0x0161: 0x9A, 0x203A: 0x9B, 0x0153: 0x9C,
	0x017E: 0x9E, 0x0178: 0x9F,
}

// encodeWinAnsi encodes UTF-8 text as WinAnsi bytes. Line breaks stay '\n',
// tabs become spaces, carriage returns are dropped and anything WinAnsi lacks
// becomes '?'.
func encodeWinAnsi(s string) []byte {
	out := make([]byte, 0, len(s))
	for _, c := range s {
		switch {
		case c == '\n':
			out = append(out, '\n')
		case c == '\t':
			out = append(out, ' ')
		case c == '\r':
		case (c >= 32 && c <= 126) || (c >= 0xA0 && c <= 0xFF):
			out = append(out, byte(c))
		default:
			b, ok := winAnsiExtra[c]
			if !ok {
				b = '?'
			}
			out = append(out, b)
		}
	}
	return out
}

// glyphWidth is the width of one WinAnsi byte in 1/1000 em. Bytes outside
// ASCII use an estimate close to the accented letters they mostly are.
func glyphWidth(b byte, font Font) uint64 {
	if b >= 32 && b <= 126 {
		if font == Bold {
			return uint64(helveticaBold[b-32])
		}
		return uint64(helvetica[b-32])
	}
	if b >= 0xC0 && b <= 0xDE {
		return 722
	}
	if font == Bold {
		return 611
	}
	return 556
}

// textWidth is the width of text at size points, in hundredths of a point.
func textWidth(text []byte, font Font, size uint64) uint64 {
	var units uint64
	for _, b := range text {
		units += glyphWidth(b, font)
	}
	return units * size / 10
}

// wrap breaks text into lines no wider than maxWidth (hundredths of a point).
// It breaks at spaces and at '\n', and splits a word only when the word alone
// is too wide.
func wrap(text []byte, font Font, size, maxWidth uint64) [][]byte {
	var lines [][]byte
	start := 0
	for i := 0; i <= len(text); i++ {
		if i == len(text) || text[i] == '\n' {
			lines = wrapParagraph(text[start:i], font, size, maxWidth, lines)
			start = i + 1
		}
	}
	return lines
}

func wrapParagraph(para []byte, font Font, size, maxWidth uint64, lines [][]byte) [][]byte {
	var line []byte
	wordStart := 0
	for i := 0; i <= len(para); i++ {
		if i < len(para) && para[i] != ' ' {
			continue
		}
		if i > wordStart {
			word := para[wordStart:i]
			candidate := append([]byte(nil), line...)
			if len(candidate) > 0 {
				candidate = append(candidate, ' ')
			}
			candidate = append(candidate, word...)
			if textWidth(candidate, font, size) <= maxWidth {
				line = candidate
			} else {
				if len(line) > 0 {
					lines = append(lines, line)
					line = nil
				}
				// Start the word on a new line, splitting it only where it
				// alone is wider than the line.
				for _, b := range word {
					line = append(line, b)
					if textWidth(line, font, size) > maxWidth && len(line) > 1 {
						lines = append(lines, line[:len(line)-1])
						line = []byte{b}
					}
				}
			}
		}
		wordStart = i + 1
	}
	return append(lines, line)
}
