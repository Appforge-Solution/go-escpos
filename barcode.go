package escpos

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"
)

// QRLevel is the QR error correction level.
type QRLevel byte

const (
	// QRL selects low QR error correction.
	QRL QRLevel = '0' + iota
	// QRM selects medium QR error correction.
	QRM
	// QRQ selects quartile QR error correction.
	QRQ
	// QRH selects high QR error correction.
	QRH
)

type qrSettings struct {
	size  int
	level QRLevel
}

// QROption changes one native Model 2 symbol.
type QROption func(*qrSettings)

// WithQRSize sets the module size in dots, 1..16 (Star 1..8).
func WithQRSize(size int) QROption { return func(o *qrSettings) { o.size = size } }

// WithQRLevel selects L, M, Q or H error correction.
func WithQRLevel(level QRLevel) QROption { return func(o *qrSettings) { o.level = level } }

var errQR = errors.New("escpos: invalid QR settings or payload")

// ErrQRTooWide means the QR symbol and both quiet zones exceed the print head.
var ErrQRTooWide = errors.New("escpos: QR code too wide")

// Model 2 usable data bits by version (1..40), columns L, M, Q, H.
// https://www.qrcode.com/en/about/version.html
var qrDataBits = [40][4]int{
	{152, 128, 104, 72},
	{272, 224, 176, 128},
	{440, 352, 272, 208},
	{640, 512, 384, 288},
	{864, 688, 496, 368},
	{1088, 864, 608, 480},
	{1248, 992, 704, 528},
	{1552, 1232, 880, 688},
	{1856, 1456, 1056, 800},
	{2192, 1728, 1232, 976},
	{2592, 2032, 1440, 1120},
	{2960, 2320, 1648, 1264},
	{3424, 2672, 1952, 1440},
	{3688, 2920, 2088, 1576},
	{4184, 3320, 2360, 1784},
	{4712, 3624, 2600, 2024},
	{5176, 4056, 2936, 2264},
	{5768, 4504, 3176, 2504},
	{6360, 5016, 3560, 2728},
	{6888, 5352, 3880, 3080},
	{7456, 5712, 4096, 3248},
	{8048, 6256, 4544, 3536},
	{8752, 6880, 4912, 3712},
	{9392, 7312, 5312, 4112},
	{10208, 8000, 5744, 4304},
	{10960, 8496, 6032, 4768},
	{11744, 9024, 6464, 5024},
	{12248, 9544, 6968, 5288},
	{13048, 10136, 7288, 5608},
	{13880, 10984, 7880, 5960},
	{14744, 11640, 8264, 6344},
	{15640, 12328, 8920, 6760},
	{16568, 13048, 9368, 7208},
	{17528, 13800, 9848, 7688},
	{18448, 14496, 10288, 7888},
	{19472, 15312, 10832, 8432},
	{20528, 15936, 11408, 8768},
	{21616, 16816, 12016, 9136},
	{22496, 17728, 12656, 9776},
	{23648, 18672, 13328, 10208},
}

// qrVersion uses one numeric, alphanumeric or UTF-8 byte segment.
// Mode takes four bits. Count field widths change at versions 10 and 27.
func qrVersion(data string, level QRLevel) int {
	if !utf8.ValidString(data) {
		return 0
	}
	numeric, alphanumeric := true, true
	for _, c := range data {
		if forbiddenControl(c) {
			return 0
		}
		if c >= '0' && c <= '9' {
			continue
		}
		numeric = false
		if !strings.ContainsRune("ABCDEFGHIJKLMNOPQRSTUVWXYZ $%*+-./:", c) {
			alphanumeric = false
		}
	}
	n := len(data)
	bits, counts := 8*n, [3]int{8, 16, 16}
	switch {
	case numeric:
		bits, counts = (10*n+2)/3, [3]int{10, 12, 14} // 10 bits per three digits, rounded up
	case alphanumeric:
		bits, counts = (11*n+1)/2, [3]int{9, 11, 13} // 11 bits per two characters, rounded up
	}
	for i, capacity := range qrDataBits {
		version := i + 1
		group := 0
		if version >= 27 {
			group = 2
		} else if version >= 10 {
			group = 1
		}
		if 4+counts[group]+bits <= capacity[level-QRL] {
			return version
		}
	}
	return 0
}

// QR prints a centered Model 2 code using the original validated UTF-8 bytes.
func (r *Receipt) QR(data string, opts ...QROption) *Receipt {
	if r.failed() {
		return r
	}
	if r.p.profile.QRMode == QRNone {
		return r.fail(fmt.Errorf("%w: native QR", ErrUnsupportedFeature))
	}
	o := qrSettings{size: 4, level: QRM}
	for _, opt := range opts {
		if opt == nil {
			return r.fail(errQR)
		}
		opt(&o)
	}
	if o.size < 1 || o.size > 16 || o.level < QRL || o.level > QRH || len(data) == 0 || len(data) > 7089 {
		return r.fail(errQR)
	}
	version := qrVersion(data, o.level)
	if version == 0 {
		return r.fail(errQR)
	}
	if dots := (17 + 4*version + 8) * o.size; dots > r.p.profile.WidthDots {
		return r.fail(fmt.Errorf("%w: version %d needs %d dots, have %d", ErrQRTooWide, version, dots, r.p.profile.WidthDots))
	}
	if r.p.profile.QRMode == QRStarESCGy {
		if o.size > 8 {
			return r.fail(errQR)
		}
		r.Align(AlignCenter)
		// Star uses ASCII function selectors but binary model, level, size
		// and mode. The little-endian length counts only the payload.
		r.emit(esc, gs, 'y', 'S', '0', 2)
		r.emit(esc, gs, 'y', 'S', '1', byte(o.level-QRL))
		r.emit(esc, gs, 'y', 'S', '2', byte(o.size))
		r.emit(esc, gs, 'y', 'D', '1', 0)
		r.word(len(data))
		r.emit([]byte(data)...)
		r.emit(esc, gs, 'y', 'P')
		return r.Align(AlignLeft)
	}
	r.Align(AlignCenter)
	r.emit(gs, '(', 'k', 4, 0, '1', 'A', '2', 0)
	r.emit(gs, '(', 'k', 3, 0, '1', 'C', byte(o.size))
	r.emit(gs, '(', 'k', 3, 0, '1', 'E', byte(o.level))
	r.emit(gs, '(', 'k')
	r.word(len(data) + 3)
	r.emit('1', 'P', '0')
	r.emit([]byte(data)...)
	r.emit(gs, '(', 'k', 3, 0, '1', 'Q', '0')
	return r.Align(AlignLeft)
}

// Symbology selects a GS k Function B barcode format.
type Symbology byte

const (
	// UPCA prints a UPC-A retail barcode.
	UPCA Symbology = 65
	// EAN13 prints a 13-digit EAN barcode.
	EAN13 Symbology = 67
	// EAN8 prints the compact eight-digit EAN barcode.
	EAN8 Symbology = 68
	// CODE39 prints an alphanumeric Code 39 barcode.
	CODE39 Symbology = 69
	// ITF prints numeric pairs using Interleaved 2 of 5.
	ITF Symbology = 70
	// CODE128 prints Code 128, starting in subset B unless a subset is specified.
	CODE128 Symbology = 73
)

// HRI controls the human-readable interpretation of barcode data.
type HRI byte

const (
	// HRINone suppresses the barcode caption.
	HRINone HRI = iota
	// HRIAbove prints the caption above the bars.
	HRIAbove
	// HRIBelow prints the caption below the bars.
	HRIBelow
	// HRIBoth prints the caption above and below the bars.
	HRIBoth
)

type barcodeSettings struct {
	height, width int
	hri           HRI
}

// BarcodeOption configures one linear barcode.
type BarcodeOption func(*barcodeSettings)

// WithBarcodeHeight sets the height in dots, 1..255.
func WithBarcodeHeight(n int) BarcodeOption { return func(o *barcodeSettings) { o.height = n } }

// WithBarcodeWidth sets the narrow module width in dots, 2..6.
func WithBarcodeWidth(n int) BarcodeOption { return func(o *barcodeSettings) { o.width = n } }

// WithHRI selects the caption position.
func WithHRI(h HRI) BarcodeOption { return func(o *barcodeSettings) { o.hri = h } }

var errBarcode = errors.New("escpos: invalid barcode settings or payload")

// ErrBarcodeTooWide means the symbol and its quiet zones exceed the print head.
var ErrBarcodeTooWide = errors.New("escpos: barcode too wide")

// Barcode validates and prints a centered length-prefixed symbol. CODE128
// defaults to subset B. Prefix decimal pairs with "{C" for numeric packing.
func (r *Receipt) Barcode(data string, sym Symbology, opts ...BarcodeOption) *Receipt {
	if r.failed() {
		return r
	}
	o := barcodeSettings{height: 80, width: 2, hri: HRIBelow}
	for _, opt := range opts {
		if opt == nil {
			return r.fail(errBarcode)
		}
		opt(&o)
	}
	if o.height < 1 || o.height > 255 || o.width < 2 || o.width > 6 ||
		o.hri > HRIBoth || len(data) == 0 || len(data) > 508 {
		return r.fail(errBarcode)
	}
	payload := barcodeData(data, sym)
	if len(payload) == 0 || len(payload) > 255 {
		return r.fail(errBarcode)
	}
	if dots := barcodeDots(sym, payload, o.width); dots > r.p.profile.WidthDots {
		return r.fail(fmt.Errorf("%w: need %d dots, have %d", ErrBarcodeTooWide, dots, r.p.profile.WidthDots))
	}
	r.Align(AlignCenter)
	r.emit(gs, 'h', byte(o.height), gs, 'w', byte(o.width), gs, 'H', byte(o.hri))
	r.emit(gs, 'k', byte(sym), byte(len(payload))).emit(payload...)
	return r.Align(AlignLeft)
}

// barcodeDots includes quiet zones (10 modules per side except retail codes).
// GS w uses separate thin and thick element widths for binary symbologies.
func barcodeDots(sym Symbology, payload []byte, w int) int {
	wide := [...]int{0, 3, 5, 8, 10, 13, 16}[w]
	switch sym {
	case EAN13, UPCA:
		return (95 + 18) * w // EAN-13: 11+7, UPC-A: 9+9
	case EAN8:
		return (67 + 14) * w
	case CODE39:
		count := len(payload) + 2 // start and stop
		if payload[0] == '*' {
			count -= 2
		}
		return count*(6*w+3*wide) + (count-1+20)*w
	case ITF:
		return len(payload)/2*(6*w+4*wide) + (6+20)*w + wide
	case CODE128:
		// After the start selector, each switch or escaped brace uses
		// two wire bytes but encodes one symbol. C pairs are always < 100.
		count := 0
		for i := 2; i < len(payload); i++ {
			if payload[i] == '{' {
				i++
			}
			count++
		}
		return ((count+2)*11 + 13 + 20) * w // start, data, check, stop, margins
	}
	return 0
}

func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func barcodeData(s string, sym Symbology) []byte {
	switch sym {
	case CODE128:
		if strings.HasPrefix(s, "{C") {
			s = s[2:]
			if len(s) == 0 || len(s)%2 != 0 || !digits(s) {
				return nil
			}
			var out []byte
			var subset byte
			for i := 0; i < len(s); i += 2 {
				// Encode 16 as two B digits before a real-time opcode. Never
				// alter the digits or emit even the two-byte DLE prefix.
				next := byte('C')
				if s[i:i+2] == "16" && i+4 <= len(s) {
					switch s[i+2 : i+4] {
					case "04", "05", "20":
						next = 'B'
					}
				}
				if subset != next {
					out = append(out, '{', next)
					subset = next
				}
				if subset == 'B' {
					out = append(out, '1', '6')
				} else {
					out = append(out, (s[i]-'0')*10+s[i+1]-'0')
				}
			}
			return out
		}
		if strings.HasPrefix(s, "{") && !strings.HasPrefix(s, "{B") {
			return nil
		}
		s = strings.TrimPrefix(s, "{B")
		if s == "" {
			return nil
		}
		for _, c := range s {
			if c < 32 || c > 126 {
				return nil
			}
		}
		return []byte("{B" + strings.ReplaceAll(s, "{", "{{"))
	case CODE39:
		body := s
		if len(s) >= 2 && s[0] == '*' && s[len(s)-1] == '*' {
			body = s[1 : len(s)-1]
		}
		if body == "" {
			return nil
		}
		for _, c := range body {
			if !strings.ContainsRune("0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ $%+-./", c) {
				return nil
			}
		}
	case ITF:
		if len(s)%2 != 0 || !digits(s) {
			return nil
		}
	case EAN8, EAN13, UPCA:
		n := map[Symbology]int{EAN8: 8, EAN13: 13, UPCA: 12}[sym]
		if !digits(s) || (len(s) != n && len(s) != n-1) {
			return nil
		}
		if len(s) == n {
			sum := 0
			for i := range s {
				weight := 1
				if (n-i)%2 == 0 {
					weight = 3
				}
				sum += int(s[i]-'0') * weight
			}
			if sum%10 != 0 {
				return nil
			}
		}
	default:
		return nil
	}
	return []byte(s)
}
