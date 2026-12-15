package escpos

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Preview decodes the emitted subset using Epson page numbers. Before
// the first ESC t it accepts UTF-8. Use PreviewWithProfile for other maps.
func Preview(raw []byte) string { return PreviewWithProfile(raw, ProfileEpsonTM80) }

// PreviewWithProfile renders logical text and markers, not typography.
// Unknown or truncated commands stop decoding with a diagnostic marker.
// Output is bounded to 1 MiB and 10,000 lines, including a truncation marker.
func PreviewWithProfile(raw []byte, p Profile) string {
	d := decoder{data: raw}
	for page, index := range p.CodepageMap {
		d.pages[index] = page
	}
	for len(d.data) > 0 && !d.truncated {
		if !d.step() {
			d.write("[INVALID]")
			break
		}
	}
	return d.out.String()
}

const (
	maxPreviewBytes = 1 << 20
	maxPreviewLines = 10000
	truncatedMarker = "[TRUNCATED]"
)

type decoder struct {
	lines     int
	truncated bool
	data      []byte
	out       strings.Builder
	pages     [256]Codepage
	page      Codepage
	qr        []byte
}

// Reserve space for the marker. Only structural line feeds reach write.
func (d *decoder) write(s string) {
	if d.truncated {
		return
	}
	d.lines += strings.Count(s, "\n")
	if d.out.Len()+len(s) > maxPreviewBytes-len(truncatedMarker) || d.lines >= maxPreviewLines {
		d.out.WriteString(truncatedMarker)
		d.truncated = true
		return
	}
	d.out.WriteString(s)
}

// Escape brackets to distinguish user content from decoder markers.
func (d *decoder) literal(c rune) {
	switch c {
	case '[':
		d.write(`\x5b`)
	case ']':
		d.write(`\x5d`)
	case '\\':
		d.write(`\\`)
	default:
		if unicode.IsPrint(c) {
			d.write(string(c))
		} else {
			s := strconv.QuoteRune(c)
			d.write(s[1 : len(s)-1])
		}
	}
}

func (d *decoder) label(prefix string, data []byte) {
	d.write(prefix)
	for len(data) > 0 && !d.truncated {
		c, n := utf8.DecodeRune(data)
		if c == utf8.RuneError && n == 1 {
			d.write(fmt.Sprintf(`\x%02x`, data[0]))
		} else {
			d.literal(c)
		}
		data = data[n:]
	}
	d.write("]\n")
}

// decode128 follows subset switches and escaped braces in the emitted subset.
func decode128(data []byte) ([]byte, bool) {
	var out []byte
	var subset byte
	for len(data) > 0 {
		b := data[0]
		data = data[1:]
		switch {
		case b == '{':
			if len(data) == 0 {
				return nil, false
			}
			switch data[0] {
			case 'C', 'B':
				subset = data[0]
			case '{':
				if subset != 'B' {
					return nil, false
				}
				out = append(out, '{')
			default:
				return nil, false
			}
			data = data[1:]
		case subset == 'C' && b < 100:
			out = append(out, '0'+b/10, '0'+b%10)
		case subset == 'B':
			out = append(out, b)
		default:
			return nil, false
		}
	}
	return out, len(out) > 0
}

func (d *decoder) take(n int) []byte {
	if n > len(d.data) {
		return nil
	}
	v := d.data[:n]
	d.data = d.data[n:]
	return v
}

func (d *decoder) step() bool {
	b := d.data[0]
	if b == fs {
		cmd := d.take(2)
		if cmd == nil {
			return false
		}
		switch cmd[1] {
		case '&', '.':
			d.page = 0
			return true
		case 'C':
			v := d.take(1)
			return v != nil && v[0] == 255
		}
		return false
	}
	if b != esc && b != gs {
		if b < 128 {
			if b == '\n' {
				d.write("\n")
			} else {
				d.literal(rune(b))
			}
			d.data = d.data[1:]
			return true
		}
		if d.page == 0 {
			c, n := utf8.DecodeRune(d.data)
			if c != utf8.RuneError || n > 1 {
				d.literal(c)
				d.data = d.data[n:]
				return true
			}
		}
		page := d.page
		if page == 0 {
			page = CP437
		}
		c := upper[page][b-128]
		if c == 0 {
			c = utf8.RuneError
		}
		d.literal(c)
		d.data = d.data[1:]
		return true
	}
	cmd := d.take(2)
	if cmd == nil {
		return false
	}
	if b == esc {
		switch cmd[1] {
		case '@':
			d.page = 0
			d.qr = nil
		case '2':
		case gs:
			return d.star()
		case 'a', 'E', '-', 'M', '3', 'R':
			return d.take(1) != nil
		case 't':
			v := d.take(1)
			if v == nil {
				return false
			}
			d.page = d.pages[v[0]]
			return d.page > 0 && d.page < pageLimit
		case 'd':
			v := d.take(1)
			if v == nil {
				return false
			}
			d.write(strings.Repeat("\n", int(v[0])))
		case 'p':
			if d.take(3) == nil {
				return false
			}
			d.write("[DRAWER]")
		case 'B':
			if d.take(2) == nil {
				return false
			}
			d.write("[BEEP]")
		case '*':
			return d.image(true)
		default:
			return false
		}
		return true
	}
	switch cmd[1] {
	case '!', 'B', 'h', 'w', 'H':
		return d.take(1) != nil
	case 'V':
		mode := d.take(1)
		if mode == nil {
			return false
		}
		switch mode[0] {
		case 0, 1, 48, 49:
		case 65, 66:
			if d.take(1) == nil {
				return false
			}
		default:
			return false
		}
		d.write("[CUT]")
	case 'v':
		return d.image(false)
	case '(':
		header := d.take(3)
		if header == nil {
			return false
		}
		body := d.take(word(header[1:]))
		if header[0] == 'D' {
			return bytes.Equal(body, []byte{20, 1, 0, 2, 0})
		}
		if header[0] != 'k' || len(body) < 3 || body[0] != '1' {
			return false
		}
		switch body[1] {
		case 'P':
			d.qr = body[3:]
		case 'Q':
			d.label("[QR: ", d.qr)
			d.qr = nil
		case 'A', 'C', 'E':
		default:
			return false
		}
	case 'k':
		header := d.take(2)
		if header == nil {
			return false
		}
		data := d.take(int(header[1]))
		if data == nil {
			return false
		}
		if Symbology(header[0]) == CODE128 {
			var ok bool
			data, ok = decode128(data)
			if !ok {
				return false
			}
		}
		d.label("[BARCODE: ", data)
	default:
		return false
	}
	return true
}

// star decodes ESC GS extensions. Consume length-delimited data as a unit,
// including any bytes that happen to look like printer commands.
func (d *decoder) star() bool {
	cmd := d.take(1)
	if cmd == nil {
		return false
	}
	switch cmd[0] {
	case 7:
		v := d.take(3)
		if v == nil || v[0] < 1 || v[0] > 2 || v[1] == 0 || v[2] == 0 {
			return false
		}
		d.write("[BEEP]")
		return true
	case 'y':
		op := d.take(1)
		if op == nil {
			return false
		}
		switch op[0] {
		case 'S':
			v := d.take(2)
			if v == nil {
				return false
			}
			switch v[0] {
			case '0':
				return v[1] == 1 || v[1] == 2
			case '1':
				return v[1] <= 3
			case '2':
				return v[1] >= 1 && v[1] <= 8
			}
		case 'D':
			v := d.take(4)
			if v == nil || v[0] != '1' || v[1] != 0 {
				return false
			}
			n := word(v[2:])
			if n == 0 || n > 7089 {
				return false
			}
			d.qr = d.take(n)
			return d.qr != nil
		case 'P':
			if d.qr == nil {
				return false
			}
			d.label("[QR: ", d.qr)
			d.qr = nil
			return true
		}
	}
	return false
}

func word(b []byte) int { return int(binary.LittleEndian.Uint16(b)) }

// Merge contiguous bands without interpreting their binary payload as text.
func (d *decoder) image(star bool) bool {
	width, height := 0, 0
	for {
		if star {
			header := d.take(3)
			if header == nil || header[0] != 33 {
				return false
			}
			width = word(header[1:])
			if d.take(3*width) == nil {
				return false
			}
			lf := d.take(1)
			if lf == nil || lf[0] != '\n' {
				return false
			}
			height += 24
			if len(d.data) < 5 || d.data[0] != esc || d.data[1] != '*' || word(d.data[3:]) != width {
				break
			}
		} else {
			header := d.take(6)
			if header == nil || header[0] != '0' || header[1] != 0 {
				return false
			}
			stride, rows := word(header[2:]), word(header[4:])
			if stride == 0 || rows == 0 || rows > len(d.data)/stride {
				return false
			}
			d.take(stride * rows)
			width = stride * 8
			height += rows
			if len(d.data) < 8 || d.data[0] != gs || d.data[1] != 'v' || word(d.data[4:]) != stride {
				break
			}
		}
		d.take(2)
	}
	d.write(fmt.Sprintf("[IMAGE %dx%d]\n", width, height))
	return true
}
