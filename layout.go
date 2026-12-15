package escpos

import (
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Column defines a cell in a row. Width is in printed cells.
// Zero-width columns share the remaining space.
type Column struct {
	Text  string
	Width int
	Align Alignment
}

var errLayout = errors.New("escpos: invalid column width, alignment or row length")

func (r *Receipt) columns() int {
	n := r.p.profile.ColumnsA
	if r.font == FontB {
		n = r.p.profile.ColumnsB
	}
	return n / r.width
}

// Rule prints a full-width horizontal line.
func (r *Receipt) Rule() *Receipt { return r.RuleChar('-') }

// RuleChar repeats a single printable cell across the line.
func (r *Receipt) RuleChar(c rune) *Receipt {
	if r.failed() {
		return r
	}
	s := r.prepare(string(c))
	if s == "\n" || !utf8.ValidRune(c) || displayWidth(s) != 1 || r.columns() == 0 {
		return r.fail(errLayout)
	}
	return r.Line(strings.Repeat(s, r.columns()))
}

// KeyValue right-aligns the value on the final line of the wrapped label.
// A value too wide to share a line prints on separate right-aligned lines.
func (r *Receipt) KeyValue(left, right string) *Receipt {
	if r.failed() {
		return r
	}
	left, right = r.prepare(left), r.prepare(right)
	w := r.columns()
	n := displayWidth(right)
	if w == 0 || strings.ContainsRune(right, '\n') {
		return r.fail(errLayout)
	}
	labelWidth := w - n - 1
	var lines []string
	if labelWidth > 0 {
		lines = wrap(left, labelWidth)
	}
	if lines == nil {
		if left != "" {
			r.Columns(Column{Text: left})
		}
		return r.Columns(Column{Text: right, Align: AlignRight})
	}
	if len(lines) > maxRowBytes/w {
		return r.fail(errLayout)
	}
	for i, s := range lines {
		value := ""
		if i == len(lines)-1 {
			value = right
		}
		r.Line(s + strings.Repeat(" ", w-displayWidth(s)-displayWidth(value)) + value)
	}
	return r
}

const maxRowBytes = 4 << 20

// Columns wraps each cell independently. Fixed widths include their padding
// and no implicit gutters are inserted.
func (r *Receipt) Columns(cols ...Column) *Receipt {
	if r.failed() {
		return r
	}
	space, flex := r.columns(), 0
	if len(cols) == 0 || len(cols) > space {
		return r.fail(errLayout)
	}
	for _, col := range cols {
		if col.Width < 0 || col.Width > space || col.Align > AlignRight {
			return r.fail(errLayout)
		}
		if col.Width == 0 {
			flex++
		}
		space -= col.Width
	}
	if space < flex {
		return r.fail(errLayout)
	}
	widths := make([]int, len(cols))
	lines := make([][]string, len(cols))
	height, total := 0, 0
	for i, col := range cols {
		w := col.Width
		if w == 0 {
			w = space / flex
			space -= w
			flex--
		}
		total += len(col.Text)
		if total > 1<<20 {
			return r.fail(errLayout)
		}
		widths[i] = w
		lines[i] = wrap(r.prepare(col.Text), w)
		if lines[i] == nil {
			return r.fail(errLayout)
		}
		height = max(height, len(lines[i]))
	}
	if height > maxRowBytes/r.columns() {
		return r.fail(errLayout)
	}
	for y := 0; y < height; y++ {
		var line strings.Builder
		for i, col := range cols {
			s := ""
			if y < len(lines[i]) {
				s = lines[i][y]
			}
			pad := widths[i] - displayWidth(s)
			before := 0
			switch col.Align {
			case AlignRight:
				before = pad
			case AlignCenter:
				before = pad / 2
			}
			line.WriteString(strings.Repeat(" ", before))
			line.WriteString(s)
			line.WriteString(strings.Repeat(" ", pad-before))
		}
		r.Line(line.String())
	}
	return r
}

// All printable single-byte glyphs are narrow. UTF-8 printers commonly
// allocate two cells to East Asian wide and fullwidth characters.
func cellWidth(c rune) int {
	if c < 0x300 {
		return 1
	}
	if unicode.Is(unicode.Mn, c) || unicode.Is(unicode.Me, c) || c == 0x200d {
		return 0
	}
	switch {
	case c >= 0x1100 && c <= 0x115f, c == 0x2329, c == 0x232a,
		c >= 0x2e80 && c <= 0xa4cf && c != 0x303f,
		c >= 0xac00 && c <= 0xd7a3, c >= 0xf900 && c <= 0xfaff,
		c >= 0xfe10 && c <= 0xfe19, c >= 0xfe30 && c <= 0xfe6f,
		c >= 0xff01 && c <= 0xff60, c >= 0xffe0 && c <= 0xffe6,
		c >= 0x1b000 && c <= 0x1b2ff, c >= 0x1f300 && c <= 0x1faff,
		c >= 0x20000 && c <= 0x3fffd:
		return 2
	}
	return 1
}

func displayWidth(s string) int {
	n := 0
	for _, c := range s {
		n += cellWidth(c)
	}
	return n
}

// wrap returns nil if a single glyph cannot fit the requested column.
func wrap(s string, width int) []string {
	var out []string
	for paragraph := range strings.SplitSeq(s, "\n") {
		for {
			used, end, space := 0, len(paragraph), -1
			for i, c := range paragraph {
				if c == ' ' && i > 0 {
					space = i
				}
				used += cellWidth(c)
				if used > width {
					end = i
					if space > 0 {
						end = space
					}
					break
				}
			}
			if end == 0 && paragraph != "" {
				return nil
			}
			out = append(out, paragraph[:end])
			paragraph = strings.TrimLeft(paragraph[end:], " ")
			if paragraph == "" {
				break
			}
		}
	}
	return out
}
