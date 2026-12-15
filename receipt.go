package escpos

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
)

const (
	esc = 0x1b
	gs  = 0x1d
	fs  = 0x1c
)

// Receipt buffers a single job. Once an operation fails subsequent operations
// are ignored. Bytes and Print both report the first error.
type Receipt struct {
	p             *Printer
	buf           []byte
	err           error
	page          Codepage
	font          Font
	width, height int
	bold          bool
	lineOpen      bool
}

// ErrUnsupportedFeature indicates a command unavailable on the chosen profile.
var ErrUnsupportedFeature = errors.New("escpos: unsupported feature")

// NewReceipt resets the printer and selects the US ASCII international set.
func (p *Printer) NewReceipt() *Receipt {
	r := &Receipt{p: p, width: 1, height: 1, buf: []byte{esc, '@', esc, 'R', 0}}
	if p == nil || (p.err == nil && p.profile.WidthDots == 0) {
		r.err = errors.New("escpos: uninitialized printer")
	} else {
		r.err = p.err
		if p.profile.EpsonRealtimeGuard {
			// GS ( D, m=20: disable DLE DC4 pulse and power-off after ESC @.
			r.emit(gs, '(', 'D', 5, 0, 20, 1, 0, 2, 0)
		}
		if p.profile.SunmiEncoding {
			if p.profile.UTF8 {
				r.emit(fs, '&', fs, 'C', 255)
			} else {
				r.emit(fs, '.')
			}
		}
	}
	return r
}

func (r *Receipt) failed() bool {
	if r.p == nil {
		r.fail(errors.New("escpos: call NewReceipt before building a job"))
	}
	return r.err != nil
}

// Format omits customer text, image bytes, and codes.
func (Receipt) Format(f fmt.State, verb rune) { io.WriteString(f, "escpos.Receipt([redacted])") }

// MarshalJSON prevents accidentally persisting a live receipt as application data.
func (Receipt) MarshalJSON() ([]byte, error) {
	return nil, errors.New("escpos: receipts cannot be serialized as JSON")
}

func (r *Receipt) fail(err error) *Receipt {
	if r.err == nil {
		r.err = err
	}
	return r
}
func (r *Receipt) emit(b ...byte) *Receipt {
	if r.err == nil {
		r.buf = append(r.buf, b...)
	}
	return r
}

// ErrRealtimeCollision means the serialized job contains a real-time command.
var ErrRealtimeCollision = errors.New("escpos: real-time command collision")

// Search the wire stream without interpreting command or payload boundaries.
// OpenCashDrawer uses ESC p, so no builder operation needs a DLE exemption.
func realtimeIndex(b []byte) int {
	for i := 0; i+2 < len(b); i++ {
		j := bytes.IndexByte(b[i:len(b)-2], 0x10)
		if j < 0 {
			break
		}
		i += j
		n := b[i+2]
		switch b[i+1] {
		case 4:
			if n >= 1 && n <= 4 {
				return i
			}
		case 5:
			if n <= 2 {
				return i
			}
		case 20:
			if n >= 1 && n <= 8 {
				return i
			}
		}
	}
	return -1
}

func (r *Receipt) validateJob() error {
	if r.failed() {
		return r.err
	}
	if realtimeIndex(r.buf) >= 0 {
		r.fail(ErrRealtimeCollision)
		return r.err
	}
	return nil
}

// Bytes returns an independent snapshot without writing to the printer.
func (r *Receipt) Bytes() ([]byte, error) {
	if err := r.validateJob(); err != nil {
		return nil, err
	}
	return bytes.Clone(r.buf), nil
}

// Print sends the entire job once. A transport error may mean partial delivery.
func (r *Receipt) Print() error { return r.PrintContext(context.Background()) }

// PrintContext sends this receipt with cancellation. See Printer.PrintContext.
func (r *Receipt) PrintContext(ctx context.Context) error {
	if r.failed() {
		return r.err
	}
	return r.p.PrintContext(ctx, r)
}

// Text appends UTF-8 text without a trailing line feed.
func (r *Receipt) Text(s string) *Receipt {
	s = r.prepare(s)
	if s != "" {
		r.encode(s)
		r.lineOpen = s[len(s)-1] != '\n'
	}
	return r
}

// Line appends text and a line feed.
func (r *Receipt) Line(s string) *Receipt {
	r.Text(s)
	r.lineOpen = false
	return r.emit('\n')
}

// Alignment is used by text columns, graphics and symbols.
type Alignment uint8

const (
	// AlignLeft aligns content to the left margin.
	AlignLeft Alignment = iota
	// AlignCenter centers content within the available width.
	AlignCenter
	// AlignRight aligns content to the right margin.
	AlignRight
)

func (r *Receipt) flushLine() *Receipt {
	if r.lineOpen {
		r.emit('\n')
		r.lineOpen = false
	}
	return r
}

// Align starts a fresh line if necessary and changes the current alignment.
func (r *Receipt) Align(a Alignment) *Receipt {
	if a > AlignRight {
		return r.fail(errLayout)
	}
	return r.flushLine().emit(esc, 'a', byte(a))
}

// Left prints one left-aligned line.
func (r *Receipt) Left(s string) *Receipt { return r.Align(AlignLeft).Line(s) }

// Center prints one centered line and restores left alignment.
func (r *Receipt) Center(s string) *Receipt { return r.Align(AlignCenter).Line(s).Align(AlignLeft) }

// Right prints one right-aligned line and restores left alignment.
func (r *Receipt) Right(s string) *Receipt { return r.Align(AlignRight).Line(s).Align(AlignLeft) }

// Title prints a centered double-size bold line and restores previous styling.
func (r *Receipt) Title(s string) *Receipt {
	w, h, b := r.width, r.height, r.bold
	return r.Align(AlignCenter).Bold(true).Size(2, 2).Line(s).Size(w, h).Bold(b).Align(AlignLeft)
}

func flag(on bool) byte {
	if on {
		return 1
	}
	return 0
}

// Bold toggles emphasis.
func (r *Receipt) Bold(on bool) *Receipt { r.bold = on; return r.emit(esc, 'E', flag(on)) }

// Underline toggles single-dot underlining.
func (r *Receipt) Underline(on bool) *Receipt { return r.emit(esc, '-', flag(on)) }

// Invert toggles white-on-black printing.
func (r *Receipt) Invert(on bool) *Receipt { return r.emit(gs, 'B', flag(on)) }

// Size sets width and height independently from 1 to 8.
func (r *Receipt) Size(w, h int) *Receipt {
	if w < 1 || w > 8 || h < 1 || h > 8 {
		return r.fail(errors.New("escpos: size must be 1..8"))
	}
	r.width, r.height = w, h
	return r.emit(gs, '!', byte((w-1)<<4|(h-1)))
}

// Font selects one of the printer's two fixed-width fonts.
type Font uint8

const (
	// FontA selects the printer's standard fixed-width font.
	FontA Font = iota
	// FontB selects the printer's narrower fixed-width font.
	FontB
)

// Font changes the font and corresponding layout width.
func (r *Receipt) Font(font Font) *Receipt {
	if font > FontB {
		return r.fail(errors.New("escpos: invalid font"))
	}
	r.font = font
	return r.emit(esc, 'M', byte(font))
}

// Feed advances 0..255 lines.
func (r *Receipt) Feed(lines int) *Receipt {
	if lines < 0 || lines > 255 {
		return r.fail(errors.New("escpos: feed must be 0..255"))
	}
	r.lineOpen = false
	return r.emit(esc, 'd', byte(lines))
}

// Cut feeds to the cutter and requests a partial cut (GS V Function B).
func (r *Receipt) Cut() *Receipt { return r.flushLine().emit(gs, 'V', 66, 0) }

// CutFull feeds to the cutter and requests a full cut (GS V Function B).
func (r *Receipt) CutFull() *Receipt { return r.flushLine().emit(gs, 'V', 65, 0) }

// OpenCashDrawer pulses output 0 (pin 2) or 1 (pin 5).
func (r *Receipt) OpenCashDrawer(pin int) *Receipt {
	if pin < 0 || pin > 1 {
		return r.fail(errors.New("escpos: drawer output must be 0 or 1"))
	}
	return r.emit(esc, 'p', byte(pin), 25, 250)
}

// Beep uses the profile's buzzer command or reports ErrUnsupportedFeature.
func (r *Receipt) Beep() *Receipt {
	if r.failed() {
		return r
	}
	switch r.p.profile.BuzzerMode {
	case BuzzerESCB:
		return r.emit(esc, 'B', 1, 1)
	case BuzzerStarBEL:
		return r.emit(esc, gs, 7, 1, 1, 1) // m, t1, t2
	default:
		return r.fail(fmt.Errorf("%w: buzzer", ErrUnsupportedFeature))
	}
}

// Raw copies trusted commands verbatim. Restore font, size and alignment
// yourself if changed. The next encoded glyph reselects its page.
// Raw cannot bypass the real-time scan. Nonempty input may leave a line open.
func (r *Receipt) Raw(b []byte) *Receipt {
	r.page = 0
	if len(b) > 0 {
		r.lineOpen = true
	}
	return r.emit(b...)
}
