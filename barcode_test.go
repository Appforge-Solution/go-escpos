package escpos

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestQR(t *testing.T) {
	const want = "\x1ba\x01" +
		"\x1d(k\x04\x001A2\x00" +
		"\x1d(k\x03\x001C\x06" +
		"\x1d(k\x03\x001E3" +
		"\x1d(k\x07\x001P0a€" +
		"\x1d(k\x03\x001Q0\x1ba\x00"
	exact(t, job().QR("a€", WithQRLevel(QRH), WithQRSize(6)), want)
	for level := QRL; level <= QRH; level++ {
		s := strings.Repeat("x", 257) + "xyz"
		raw := built(t, job().QR(s, WithQRLevel(level)))
		if !bytes.Contains(raw, []byte{29, 40, 107, 7, 1, 49, 80, 48}) || !bytes.Contains(raw, []byte{49, 69, byte(level)}) || Preview(raw) != "[QR: "+s+"]\n" {
			t.Fatal("length or level")
		}
	}
	built(t, job().QR(strings.Repeat("1", 7089), WithQRLevel(QRL), WithQRSize(3)))
	for _, r := range []*Receipt{job().QR(""), job().QR("x", nil), job().QR("x", WithQRSize(0)), job().QR("x", WithQRSize(17)), job().QR("x", WithQRLevel(0)), job().QR(strings.Repeat("x", 1274), WithQRLevel(QRH)), job().QR(strings.Repeat("1", 7090))} {
		rejected(t, r)
	}
}

func TestBarcode(t *testing.T) {
	for _, tc := range []struct {
		sym                     Symbology
		input, command, display string
	}{
		{CODE128, "Hi", "I\x04{BHi", "Hi"},
		{CODE128, "{BHi{", "I\x06{BHi{{", "Hi{"},
		{CODE128, "{C002799", "I\x05{C\x00\x1bc", "002799"},
		{EAN13, "4006381333931", "C\x0d4006381333931", "4006381333931"},
		{EAN8, "96385074", "D\x0896385074", "96385074"},
		{UPCA, "036000291452", "A\x0c036000291452", "036000291452"},
		{CODE39, "A-1", "E\x03A-1", "A-1"},
		{ITF, "0123", "F\x040123", "0123"},
	} {
		r := job().Barcode(tc.input, tc.sym, WithBarcodeHeight(65), WithBarcodeWidth(3), WithHRI(HRIAbove))
		exact(t, r, "\x1ba\x01\x1dhA\x1dw\x03\x1dH\x01\x1dk"+tc.command+"\x1ba\x00")
		if Preview(built(t, r)) != "[BARCODE: "+tc.display+"]\n" {
			t.Fatal(tc.input)
		}
	}
	built(t, job().Barcode("400638133393", EAN13).Barcode("9638507", EAN8).Barcode("03600029145", UPCA).Barcode("*ABC*", CODE39))
}

func TestRejectInvalidBarcode(t *testing.T) {
	for sym, inputs := range map[Symbology][]string{
		EAN13: {"4006381333930", "123", "40063813339a"}, EAN8: {"96385075", "abcdefg"}, UPCA: {"036000291453", "123"}, ITF: {"1", "a2", "123"}, CODE39: {"lower", "A*B", "**", "@", ""}, CODE128: {"{B", "{Afoo", "{C", "{C123", "{C1a", "é", "a\n", strings.Repeat("x", 254), strings.Repeat("x", 509)}, 255: {"unknown"},
	} {
		for _, s := range inputs {
			rejected(t, job().Barcode(s, sym))
		}
	}
	for _, opt := range []BarcodeOption{nil, WithHRI(5), WithBarcodeHeight(0), WithBarcodeHeight(256), WithBarcodeWidth(1), WithBarcodeWidth(7)} {
		rejected(t, job().Barcode("1", CODE128, opt))
	}
}

func FuzzPreview(f *testing.F) {
	raw, _ := job().Title("A").Text("ő€").QR("hello").Barcode("1234", ITF).Cut().Bytes()
	f.Add(raw)
	f.Add([]byte{27, 116, 0, 255})
	f.Add([]byte{29, 118, 48, 0, 255, 255, 255, 255})
	f.Fuzz(func(t *testing.T, data []byte) { _ = Preview(data) })
}

func TestPreviewTruncated(t *testing.T) {
	for _, cmd := range []string{"\x1b", "\x1bt", "\x1bt\xff", "\x1b?", "\x1bd", "\x1bp", "\x1bB", "\x1b*", "\x1b*!\x01\x00abc", "\x1b*!\x02\x00", "\x1dV", "\x1d(k", "\x1d(k\x03\x001P", "\x1d(k\x03\x001X0", "\x1d?", "\x1dv0", "\x1dv0\x00\x01\x00\x01\x00", "\x1dk", "\x1dkI\x09x", "\x1c", "\x1cX"} {
		if !strings.HasSuffix(Preview([]byte(cmd)), "[INVALID]") {
			t.Errorf("accepted %x", cmd)
		}
	}
	if Preview([]byte{0x82}) != "é" || Preview([]byte{27, 't', 16, 0x81}) != "�" {
		t.Fatal("invalid glyph")
	}
}

func TestStarQR(t *testing.T) {
	const want = "\x1ba\x01\x1b\x1dyS0\x02\x1b\x1dyS1\x03\x1b\x1dyS2\x06" +
		"\x1b\x1dyD1\x00\x04\x00a€\x1b\x1dyP\x1ba\x00\x1b\x1d\x07\x01\x01\x01"
	for _, p := range []Profile{ProfileStarESC58, ProfileStarESC80, ProfileStar58, ProfileStar80} {
		for _, r := range []*Receipt{New(nil, p).NewReceipt().QR("x"), New(nil, p).NewReceipt().Beep()} {
			if _, err := r.Bytes(); !errors.Is(err, ErrUnsupportedFeature) {
				t.Fatal(err)
			}
		}
		p.QRMode, p.BuzzerMode = QRStarESCGy, BuzzerStarBEL
		printer := New(nil, p)
		exact(t, printer.NewReceipt().QR("a€", WithQRLevel(QRH), WithQRSize(6)).Beep(), want)
		rejected(t, printer.NewReceipt().QR("x", WithQRSize(9)))
		for level := QRL; level <= QRH; level++ {
			data := strings.Repeat("x", 255) + "abcde"
			raw := built(t, printer.NewReceipt().QR(data, WithQRLevel(level), WithQRSize(4)).Beep().Cut())
			if !bytes.Contains(raw, []byte{esc, gs, 'y', 'D', '1', 0, 4, 1}) ||
				!bytes.Contains(raw, []byte{esc, gs, 'y', 'S', '1', byte(level - QRL)}) ||
				PreviewWithProfile(raw, p) != "[QR: "+data+"]\n[BEEP][CUT]" {
				t.Fatalf("%x", raw)
			}
		}
	}
	for _, cmd := range []string{"\x1bR", "\x1dVA", "\x1dVB", "\x1dV\x02", "\x1b\x1d", "\x1b\x1d\x07\x01\x01", "\x1b\x1dy", "\x1b\x1dyS2", "\x1b\x1dyS2\x09", "\x1b\x1dyD1\x00\x02\x00a", "\x1b\x1dyD1\x01\x01\x00a", "\x1b\x1dyP"} {
		if got := Preview([]byte(cmd)); got != "[INVALID]" {
			t.Errorf("%x => %q", cmd, got)
		}
	}
}

func TestBarcodeHeadWidth(t *testing.T) {
	var out bytes.Buffer
	printer := New(&out, ProfileGeneric58)
	for _, tc := range []struct {
		sym     Symbology
		data    string
		w, dots int
	}{
		{CODE128, strings.Repeat("x", 30), 2, 770},
		{CODE128, strings.Repeat("x", 12), 2, 374},
		{CODE128, strings.Repeat("x", 13), 2, 396},
		{CODE128, "{C" + strings.Repeat("12", 12), 2, 374},
		{CODE128, "{B" + strings.Repeat("{", 12), 2, 374},
		{EAN8, "9638507", 4, 324},
		{EAN13, "400638133393", 4, 452},
		{UPCA, "03600029145", 4, 452},
		{CODE39, "*ABC*", 2, 183},
		{CODE39, "ABCDEFGHIJ", 2, 386},
		{ITF, "0123", 2, 121},
		{ITF, strings.Repeat("12", 11), 2, 409},
	} {
		if n := barcodeDots(tc.sym, barcodeData(tc.data, tc.sym), tc.w); n != tc.dots {
			t.Errorf("symbol %d: got %d want %d", tc.sym, n, tc.dots)
		}
		r := printer.NewReceipt().Barcode(tc.data, tc.sym, WithBarcodeWidth(tc.w))
		if tc.dots <= 384 {
			built(t, r)
		} else if err := r.Print(); !errors.Is(err, ErrBarcodeTooWide) || out.Len() != 0 {
			t.Fatalf("%d dots: %v", tc.dots, err)
		}
	}
}

func TestCode128RealtimeSwitch(t *testing.T) {
	for _, tc := range []struct {
		input, wire string
		symbols     int
	}{
		{"{C1620010001", "{B16{C\x14\x01\x00\x01", 7},
		{"{C1605", "{B16{C\x05", 4},
		{"{C1604", "{B16{C\x04", 4},
		{"{C001604011605", "{C\x00{B16{C\x04\x01{B16{C\x05", 12},
	} {
		b := built(t, job().Barcode(tc.input, CODE128))
		if !bytes.Contains(b, append([]byte{gs, 'k', 'I', byte(len(tc.wire))}, tc.wire...)) ||
			Preview(b) != "[BARCODE: "+tc.input[2:]+"]\n" {
			t.Fatalf("%q: %x", tc.input, b)
		}
		for _, op := range []byte{4, 5, 20} {
			if bytes.Contains(b, []byte{16, op}) {
				t.Fatalf("%x", b)
			}
		}
		if dots := barcodeDots(CODE128, []byte(tc.wire), 2); dots != (tc.symbols*11+55)*2 {
			t.Fatal(dots)
		}
	}
	// Twelve symbols fit 384 dots. One more after switching does not.
	p := New(nil, ProfileGeneric58)
	built(t, p.NewReceipt().Barcode("{C1604"+strings.Repeat("12", 8), CODE128))
	if _, err := p.NewReceipt().Barcode("{C1604"+strings.Repeat("12", 9), CODE128).Bytes(); !errors.Is(err, ErrBarcodeTooWide) {
		t.Fatal(err)
	}
}

func TestQRLengthIsNotRealtime(t *testing.T) {
	// Little-endian length 0x0410 precedes the ASCII function selector 0x31.
	data := strings.Repeat("x", 0x0410-3)
	b := built(t, job().QR(data))
	if !bytes.Contains(b, []byte{gs, '(', 'k', 16, 4, '1', 'P', '0'}) || Preview(b) != "[QR: "+data+"]\n" {
		t.Fatal("valid QR length rejected or altered")
	}
}

func TestQRVersionsAndWidth(t *testing.T) {
	for _, tc := range []struct {
		char        string
		first, last [4]int
	}{
		{"1", [4]int{41, 34, 27, 17}, [4]int{7089, 5596, 3993, 3057}},
		{"A", [4]int{25, 20, 16, 10}, [4]int{4296, 3391, 2420, 1852}},
		{"x", [4]int{17, 14, 11, 7}, [4]int{2953, 2331, 1663, 1273}},
	} {
		for i := range 4 {
			for n, want := range map[int]int{tc.first[i]: 1, tc.first[i] + 1: 2, tc.last[i]: 40, tc.last[i] + 1: 0} {
				if v := qrVersion(strings.Repeat(tc.char, n), QRL+QRLevel(i)); v != want {
					t.Errorf("%s level %d n %d: v%d want %d", tc.char, i, n, v, want)
				}
			}
		}
	}
	for _, tc := range []struct {
		profile Profile
		n, size int
	}{
		{ProfileGeneric58, 1200, 16},
		{ProfileEpsonTM80, 2331, 4},
		{ProfileGeneric58, 15, 12}, // V2 needs 396 dots including quiet zones.
	} {
		var out bytes.Buffer
		r := New(&out, tc.profile).NewReceipt().QR(strings.Repeat("x", tc.n), WithQRSize(tc.size))
		if err := r.Print(); !errors.Is(err, ErrQRTooWide) || out.Len() != 0 {
			t.Fatal(err)
		}
	}
	built(t, New(nil, ProfileGeneric58).NewReceipt().QR("€€€€ab", WithQRSize(12)))
	if qrVersion("€€€€abc", QRM) != 2 {
		t.Fatal("UTF-8 byte length")
	}
}

func TestBoundedPreview(t *testing.T) {
	for _, data := range [][]byte{
		bytes.Repeat([]byte{esc, 'd', 255}, (1<<20)/3),
		bytes.Repeat([]byte("€"), 1<<19),
		bytes.Repeat([]byte{'['}, 1<<20),
	} {
		got := Preview(data)
		if !strings.HasSuffix(got, "[TRUNCATED]") || len(got) > 1<<20 || strings.Count(got, "\n") >= 10000 || !utf8.ValidString(got) {
			t.Fatalf("length %d", len(got))
		}
	}
}

func TestPreviewEscape(t *testing.T) {
	if got := Preview(built(t, job().Line("[CUT]").QR("q\n[CUT]\r\t").Barcode("[CUT]", CODE128).Cut())); got != "\\x5bCUT\\x5d\n[QR: q\\n\\x5bCUT\\x5d\\r\\t]\n[BARCODE: \\x5bCUT\\x5d]\n[CUT]" {
		t.Fatal(got)
	}
	payload := "\n[CUT]\x1b[31m\x07\x9b\r\u009b\u202e"
	for _, raw := range []string{
		"\x1d(k" + string(byte(len(payload)+3)) + "\x001P0" + payload + "\x1d(k\x03\x001Q0",
		"\x1b\x1dyD1\x00" + string(byte(len(payload))) + "\x00" + payload + "\x1b\x1dyP",
		"\x1dkE" + string(byte(len(payload))) + payload,
	} {
		got := Preview([]byte(raw))
		if strings.ContainsAny(got, "\x1b\x07\r\u009b\u202e") || strings.Contains(got, "[CUT]") || strings.Count(got, "\n") != 1 || !strings.Contains(got, `\x1b`) {
			t.Fatalf("%q", got)
		}
	}
	if got := Preview([]byte("a\r\x07\u009b\u202e[CUT]\x1b[31m")); got != `a\r\a\u009b\u202e\x5bCUT\x5d[INVALID]` {
		t.Fatalf("%q", got)
	}
}
