package escpos

import (
	"bytes"
	"errors"
	"fmt"
	"maps"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

const initBytes = "\x1b@\x1bR\x00"
const epsonInit = initBytes + "\x1d(D\x05\x00\x14\x01\x00\x02\x00"

func testInit(p Profile) string {
	if p.EpsonRealtimeGuard {
		return epsonInit
	}
	return initBytes
}

func job() *Receipt { return New(nil, ProfileEpsonTM80).NewReceipt() }
func built(t *testing.T, r *Receipt) []byte {
	t.Helper()
	data, err := r.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func exact(t *testing.T, r *Receipt, want string) {
	t.Helper()
	want = testInit(r.p.profile) + want
	if got := built(t, r); string(got) != want {
		t.Fatalf("got % x, want % x", got, want)
	}
}
func rejected(t *testing.T, r *Receipt) {
	t.Helper()
	if data, err := r.Bytes(); data != nil || err == nil || r.Print() != err {
		t.Fatalf("invalid job: got %d bytes, %v", len(data), err)
	}
}

func TestCommands(t *testing.T) {
	exact(t, job(), "")
	exact(t, job().Bold(true).Underline(true).Invert(true).Font(FontB).Size(8, 3).Bold(false).Underline(false).Invert(false).Font(FontA), "\x1bE\x01\x1b-\x01\x1dB\x01\x1bM\x01\x1d!\x72\x1bE\x00\x1b-\x00\x1dB\x00\x1bM\x00")
	exact(t, job().Title("A"), "\x1ba\x01\x1bE\x01\x1d!\x11A\n\x1d!\x00\x1bE\x00\x1ba\x00")
	exact(t, job().Text("a").Line("b").Center("c").Right("d"), "ab\n\x1ba\x01c\n\x1ba\x00\x1ba\x02d\n\x1ba\x00")
	r := New(nil, ProfileGeneric80).NewReceipt().Feed(255).Cut().CutFull().OpenCashDrawer(0).OpenCashDrawer(1).Beep().Raw([]byte("X"))
	exact(t, r, "\x1bd\xff\x1dVB\x00\x1dVA\x00\x1bp\x00\x19\xfa\x1bp\x01\x19\xfa\x1bB\x01\x01X")
	if Preview(built(t, r)) != strings.Repeat("\n", 255)+"[CUT][CUT][DRAWER][DRAWER][BEEP]X" {
		t.Fatal("preview")
	}
}

func TestValidation(t *testing.T) {
	for _, r := range []*Receipt{
		job().Size(0, 1), job().Size(1, 9), job().Font(2), job().Feed(256), job().Feed(-1), job().OpenCashDrawer(3),
		job().Text("untrusted\x1dV\x00"), job().Line("\xff"), job().Text(strings.Repeat("x", 1<<20+1)), job().RuleChar('\n'),
		job().Columns(), job().Columns(Column{Width: -1}), job().Columns(Column{Width: 48}, Column{}), job().Columns(Column{Align: 3}), job().KeyValue("a", "b\nc"),
		New(nil, ProfileEpsonTM80.WithWidthMM(44)).NewReceipt(), New(nil, ProfileGeneric80.WithRasterChunkHeight(0)).NewReceipt(),
		New(nil, ProfileEpsonTM80.WithCodepageIndex(CP852, 0)).NewReceipt(), New(nil, ProfileGeneric58, nil).NewReceipt(),
		New(nil, ProfileGeneric80, WithFallback(42)).NewReceipt(), new(Printer).NewReceipt(), new(Receipt).Rule(), new(Receipt).Text("abc"),
	} {
		rejected(t, r)
	}
	var out bytes.Buffer
	r := New(&out, ProfileEpsonTM58, WithFallback(FallbackError)).NewReceipt().Line("ok").Text("🙂").Size(0, 0).ImageFile("missing").Cut()
	rejected(t, r)
	if !errors.Is(r.Print(), ErrUnmappable) || out.Len() != 0 {
		t.Fatal("lost error or partial print")
	}
}

func TestTables(t *testing.T) {
	// FNV-style checksums over the 128 Unicode scalars from each source map.
	// Undefined byte positions count as zero.
	checks := map[Codepage]uint32{
		CP852:     0x899a8f6b,
		CP858:     0x53cd75fb,
		WPC1250:   0xc32c85ab,
		WPC1252:   0xb4965c11,
		CP866:     0xb6127f9d,
		WPC1251:   0x75a86885,
		CP737:     0x61ace942,
		WPC1253:   0xba71c12b,
		CP857:     0xcaf2381,
		WPC1254:   0xd5f36ef1,
		WPC1257:   0x2242dadf,
		ISO8859_2: 0x7f3542e,
		CP850:     0x4ecd0c50,
		CP437:     0x674327c0,
	}
	if len(checks) != len(upper) {
		t.Fatal("missing table")
	}
	for page, want := range checks {
		table := upper[page]
		if len(table) != 128 {
			t.Fatalf("page %d: %d entries", page, len(table))
		}
		hash := uint32(2166136261)
		p := ProfileGeneric80
		p.CodepageMap = CodepageMap{page: 99}
		printer := New(nil, p, WithFallback(FallbackError))
		for i, c := range table {
			hash = (hash ^ uint32(c)) * 16777619
			if c == 0 || unicode.IsControl(c) {
				continue
			}
			b := built(t, printer.NewReceipt().Text(string(c)))
			want := string(c)
			if !unicode.IsPrint(c) {
				want = fmt.Sprintf(`\u%04x`, c)
			}
			if !bytes.Equal(b, []byte{27, 64, 27, 82, 0, 27, 116, 99, byte(i + 128)}) || PreviewWithProfile(b, p) != want {
				t.Fatalf("page %d byte %#x", page, i+128)
			}
		}
		if hash != want {
			t.Fatalf("page %d checksum %x", page, hash)
		}
	}
}

func TestSwitching(t *testing.T) {
	exact(t, job().Text("őűŐŰ").Text(" ű"), "\x1bt\x12\x8b\xfb\x8a\xeb \xfb")
	exact(t, job().Text("ő€ł"), "\x1bt\x2d\xf5\x80\xb3")
	exact(t, job().Text("€").Text("ő").Raw([]byte{27, 64}).Text("ő"), "\x1bt\x13\xd5\x1bt\x12\x8b\x1b@\x1bt\x12\x8b")
	p := ProfileGeneric58
	p.CodepageMap = CodepageMap{CP852: 18}
	exact(t, New(nil, p).NewReceipt().Text("„șț €”"), "\"\x1bt\x12\xad\xee EUR\"")
	exact(t, New(nil, p, WithFallback(FallbackReplace)).NewReceipt().Text("€"), "?")
	exact(t, New(nil, p, WithUTF8(true)).NewReceipt().Line("șț €"), "șț €\n")
	exact(t, New(nil, ProfileSunmi58).NewReceipt().Text("ț"), "\x1c&\x1cC\xffț")
	exact(t, New(nil, ProfileSunmi80.WithUTF8(false)).NewReceipt().Text("ű"), "\x1c.\x1bt\x12\xfb")
}

func TestLanguages(t *testing.T) {
	for _, s := range []string{"Árvíztűrő tükörfúrógép €", "Größe Straße 12,50 €", "Zażółć gęślą jaźń", "Příliš žluťoučký kůň", "Ľúbim ťa", "Café crème", "Привет мир", "Καλημέρα", "İstanbul Şişli", "Ångström Æ Ø Ð", "Ő İ Ж Ω € ł ę ă ñ ß"} {
		got := Preview(built(t, New(nil, ProfileEpsonTM80, WithFallback(FallbackError)).NewReceipt().Text(s)))
		if got != s {
			t.Errorf("%q => %q", s, got)
		}
	}
	const ro = "București, Constanța"
	if Preview(built(t, New(nil, ProfileSunmi80).NewReceipt().Text(ro))) != ro || Preview(built(t, job().Text(ro))) != "Bucureşti, Constanţa" {
		t.Fatal("Romanian fallback")
	}
}

func TestProfiles(t *testing.T) {
	for _, p := range []Profile{ProfileEpsonTMT20, ProfileEpsonTMT88, ProfileRongta58, ProfileRongta80, ProfileEpsonTM58, ProfileEpsonTM80, ProfileBixolon58, ProfileBixolon80, ProfileStarESC58, ProfileStarESC80, ProfileSunmi58, ProfileSunmi80, ProfileGeneric58, ProfileGeneric80, ProfileXprinter58, ProfileXprinter80} {
		if err := p.validate(); err != nil {
			t.Fatal(err)
		}
		const sample = "ŐőűŰ Ł € Я"
		if PreviewWithProfile(built(t, New(nil, p).NewReceipt().Text(sample)), p) != sample {
			t.Fatal(p)
		}
	}
	p := ProfileXprinter80.WithWidthMM(58).WithCodepageIndex(WPC1250, 72)
	printer := New(nil, p)
	delete(p.CodepageMap, WPC1250)
	exact(t, printer.NewReceipt().Text("ő€"), "\x1bt\x48\xf5\x80")
	if _, ok := ProfileXprinter80.CodepageMap[WPC1250]; ok || ProfileBixolon58.CodepageMap[WPC1250] != 47 || ProfileEpsonTM58.CodepageMap[WPC1253] != 47 {
		t.Fatal("profile alias or wrong table")
	}
}

func TestLayout(t *testing.T) {
	for _, p := range []Profile{ProfileEpsonTM58, ProfileEpsonTM80, ProfileSunmi58, ProfileSunmi80} {
		r := New(nil, p).NewReceipt().Rule().KeyValue("Kürtőskalács (fahéjas) nagy adag, házi öntettel", "1 850 Ft").Columns(Column{Text: "Ő", Width: 4}, Column{Text: "Kávé", Align: AlignCenter}, Column{Text: "2 €", Width: 6, Align: AlignRight})
		lines := strings.Split(strings.TrimSuffix(Preview(built(t, r)), "\n"), "\n")
		for _, s := range lines {
			if utf8.RuneCountInString(s) != p.ColumnsA {
				t.Fatal(s)
			}
		}
		if !strings.HasSuffix(lines[len(lines)-2], "1 850 Ft") || !strings.HasSuffix(lines[len(lines)-1], "   2 €") {
			t.Fatal(lines)
		}
	}
	exact(t, job().Size(2, 1).Font(FontB).RuleChar('='), "\x1d!\x10\x1bM\x01"+strings.Repeat("=", 32)+"\n")
	exact(t, job().Columns(Column{"abcdef", 3, AlignLeft}, Column{"x", 5, AlignCenter}, Column{"z", 2, AlignRight}), "abc  x   z\ndef       \n")
	p := ProfileGeneric58
	p.CodepageMap = CodepageMap{CP852: 18}
	exact(t, New(nil, p).NewReceipt().KeyValue("a", "€"), "a"+strings.Repeat(" ", 28)+"EUR\n")
	exact(t, job().Size(8, 1).KeyValue("foo", "1234567"), "\x1d!\x70foo   \n123456\n     7\n")
}

func TestSnapshotsAndRedaction(t *testing.T) {
	var out bytes.Buffer
	p := New(&out, ProfileGeneric80)
	r := p.NewReceipt().Text("private-payload")
	b := built(t, r)
	b[0] = 0
	if err := r.Print(); err != nil || out.Bytes()[0] != esc {
		t.Fatal(err)
	}
	if strings.Contains(fmt.Sprintf("%+v %#v %v", p, r, *r), "private-payload") {
		t.Fatal("unredacted")
	}
}

func TestModelProfiles(t *testing.T) {
	for _, tc := range []struct {
		p          Profile
		dots, a, b int
	}{
		{ProfileEpsonTMT20, 576, 48, 64}, {ProfileEpsonTM80, 576, 48, 64}, {ProfileEpsonTMT88, 512, 42, 56},
	} {
		p := tc.p.WithWidthMM(80)
		if p.WidthDots != tc.dots || p.ColumnsA != tc.a || p.ColumnsB != tc.b {
			t.Fatal(p)
		}
		exact(t, New(nil, p).NewReceipt().Rule().Font(FontB).Rule(), strings.Repeat("-", tc.a)+"\n\x1bM\x01"+strings.Repeat("-", tc.b)+"\n")
		exact(t, New(nil, p).NewReceipt().Text("ő€"), "\x1bt\x2d\xf5\x80")
	}
	for _, p := range []Profile{ProfileXprinter58, ProfileXprinter80, ProfileEpsonTMT88.WithDOSPages()} {
		if _, ok := p.CodepageMap[WPC1250]; ok {
			t.Fatal("unexpected WPC1250")
		}
		exact(t, New(nil, p, WithFallback(FallbackError)).NewReceipt().Text("ő€"), "\x1bt\x12\x8b\x1bt\x13\xd5")
	}
	for _, p := range []Profile{ProfileRongta58, ProfileRongta80} {
		for page, slot := range (CodepageMap{CP866: 7, WPC1253: 17, CP852: 18, CP858: 19, CP737: 24, CP857: 29, ISO8859_2: 36}) {
			if p.CodepageMap[page] != slot {
				t.Errorf("page %d: want %d", page, slot)
			}
		}
		exact(t, New(nil, p).NewReceipt().Text("Я"), "\x1bt\x07\x9f")
		exact(t, New(nil, p).NewReceipt().Text("ΐ"), "\x1bt\x11\xc0")
	}
	for _, mm := range []int{-1, 0, 44, 100} {
		_, err := New(nil, ProfileGeneric80.WithWidthMM(mm)).NewReceipt().Bytes()
		if err == nil || !strings.Contains(err.Error(), "invalid paper width") {
			t.Fatal(mm, err)
		}
	}
	for _, change := range []func(*Profile){
		func(p *Profile) { p.QRMode = 99 }, func(p *Profile) { p.BuzzerMode = 99 },
	} {
		p := ProfileGeneric80
		change(&p)
		rejected(t, New(nil, p).NewReceipt())
	}
}

func TestCutPreviewAndBuzzer(t *testing.T) {
	for _, cmd := range []string{"\x1dV\x00", "\x1dV\x01", "\x1dV0", "\x1dV1", "\x1dVA\x1b", "\x1dVB\xff"} {
		if got := Preview([]byte(cmd + "X")); got != "[CUT]X" {
			t.Errorf("%x: %q", cmd, got)
		}
	}
	for _, p := range []Profile{ProfileGeneric58, ProfileXprinter80, ProfileRongta58} {
		exact(t, New(nil, p).NewReceipt().Beep(), "\x1bB\x01\x01")
	}
	for _, p := range []Profile{ProfileEpsonTM58, ProfileEpsonTMT20, ProfileEpsonTMT88, ProfileSunmi80, ProfileBixolon58, ProfileBixolon80, ProfileStarESC58, ProfileStarESC80} {
		var out bytes.Buffer
		r := New(&out, p).NewReceipt().Line("no partial receipt").Beep().Cut()
		if err := r.Print(); !errors.Is(err, ErrUnsupportedFeature) || out.Len() != 0 {
			t.Fatal(err)
		}
	}
}

func TestTextNormalization(t *testing.T) {
	for _, p := range []Profile{ProfileGeneric58, ProfileSunmi80} {
		printer := New(nil, p)
		if got := PreviewWithProfile(built(t, printer.NewReceipt().Text("a\r\nb\tc\rd\n")), p); got != "a\nb c\nd\n" {
			t.Fatal(got)
		}
		for c := rune(0); c <= 0x9f; c++ {
			if unicode.IsControl(c) && c != '\n' && c != '\r' && c != '\t' {
				rejected(t, printer.NewReceipt().Line("x\r\n"+string(c)+"y"))
			}
		}
	}
	for c := rune(0x80); c < 0xa0; c++ {
		if upper[ISO8859_2][c-128] != 0 || glyphs[c].pages != 0 {
			t.Errorf("C1 glyph %U", c)
		}
	}
	for _, tc := range []struct{ nfd, want string }{
		{"Ko\u030bszo\u0308no\u0308m", "Kőszönöm"},
		{"a\u0301rvi\u0301ztu\u030bro\u030b O\u030bU\u030b", "árvíztűrő ŐŰ"},
		{"Zaz\u0307o\u0301łc\u0301 ge\u0328s\u0301la\u0328 jaz\u0301n\u0301", "Zażółć gęślą jaźń"},
		{"Pr\u030ci\u0301lis\u030c z\u030clut\u030couc\u030cky\u0301 ku\u030an\u030c", "Příliš žluťoučký kůň"},
		{"Gro\u0308ße", "Größe"},
		{"Cafe\u0301 cre\u0300me garc\u0327on ho\u0302tel", "Café crème garçon hôtel"},
		{"I\u0307stanbul S\u0327is\u0327li Dag\u0306", "İstanbul Şişli Dağ"},
		{"an\u0303o A\u0304", "año Ā"},
	} {
		r := New(nil, ProfileEpsonTMT20, WithFallback(FallbackError)).NewReceipt().Text(tc.nfd)
		if got := Preview(built(t, r)); got != tc.want {
			t.Errorf("%q => %q, want %q", tc.nfd, got, tc.want)
		}
	}
	const ro = "S\u0326s\u0326T\u0326t\u0326 a\u0306"
	for _, page := range []Codepage{CP852, WPC1250} {
		p := ProfileGeneric58
		p.CodepageMap = CodepageMap{page: 99}
		if got := PreviewWithProfile(built(t, New(nil, p).NewReceipt().Text(ro)), p); got != "ŞşŢţ ă" {
			t.Fatal(got)
		}
	}
	exact(t, New(nil, ProfileSunmi58).NewReceipt().Text(ro), "\x1c&\x1cC\xffȘșȚț ă")
	exact(t, New(nil, ProfileEpsonTMT20, WithFallback(FallbackReplace)).NewReceipt().Text("ȘșȚț"), "????")
	rejected(t, New(nil, ProfileEpsonTMT20, WithFallback(FallbackError)).NewReceipt().Text(ro))
	p := ProfileGeneric58
	p.CodepageMap = CodepageMap{CP437: 0}
	exact(t, New(nil, p).NewReceipt().Text("ȘșȚț"), "SsTt")
}

func TestCellLayout(t *testing.T) {
	p := ProfileSunmi58
	p.ColumnsA = 10
	printer := New(nil, p)
	if displayWidth("宫保鸡丁") != 8 || displayWidth("Ａあ한") != 6 {
		t.Fatal("wide characters")
	}
	for _, tc := range []struct {
		r    *Receipt
		want string
	}{
		{printer.NewReceipt().KeyValue("宫保鸡丁", "9"), "宫保鸡丁 9\n"},
		{printer.NewReceipt().KeyValue("宫保鸡丁", "1234567"), "宫        \n保        \n鸡        \n丁 1234567\n"},
		{printer.NewReceipt().KeyValue("Long item name", "123456789"), "Long item \nname      \n 123456789\n"},
		{printer.NewReceipt().KeyValue("abc", "1234567890"), "abc       \n1234567890\n"},
		{printer.NewReceipt().KeyValue("宫", "12345678"), "宫        \n  12345678\n"},
		{printer.NewReceipt().KeyValue("A", "鸡丁"), "A     鸡丁\n"},
		{printer.NewReceipt().Columns(Column{"宫保鸡丁", 5, AlignLeft}, Column{"12", 5, AlignRight}), "宫保    12\n鸡丁      \n"},
	} {
		if got := PreviewWithProfile(built(t, tc.r), p); got != tc.want {
			t.Errorf("got %q want %q", got, tc.want)
		}
	}
	rejected(t, printer.NewReceipt().Columns(Column{Text: "宫", Width: 1}))
	rejected(t, printer.NewReceipt().RuleChar('宫'))
	rejected(t, printer.NewReceipt().RuleChar('\r'))
}

func TestRealtimeScan(t *testing.T) {
	var out bytes.Buffer
	p := New(&out, ProfileGeneric58)
	for _, tc := range []struct{ op, lo, hi byte }{{4, 1, 4}, {5, 0, 2}, {20, 1, 8}} {
		for n := 0; n < 256; n++ {
			r := p.NewReceipt().Line("before").Feed(16).Raw([]byte{tc.op}).Raw([]byte{byte(n)})
			if byte(n) < tc.lo || byte(n) > tc.hi {
				built(t, r)
				continue
			}
			if err := r.Print(); !errors.Is(err, ErrRealtimeCollision) || out.Len() != 0 {
				t.Fatalf("op %d n %d: %v, %d bytes", tc.op, n, err, out.Len())
			}
			if b, err := r.Bytes(); b != nil || !errors.Is(err, ErrRealtimeCollision) {
				t.Fatal(b, err)
			}
		}
	}
	exact(t, p.NewReceipt().OpenCashDrawer(0), "\x1bp\x00\x19\xfa")
	for _, profile := range []Profile{ProfileEpsonTM58, ProfileEpsonTMT20, ProfileEpsonTMT88, ProfileEpsonTMT88Legacy, ProfileEpsonTM80} {
		b := built(t, New(nil, profile).NewReceipt().Line("safe"))
		if string(b) != epsonInit+"safe\n" || Preview(b) != "safe\n" {
			t.Fatalf("%x", b)
		}
	}
	for _, profile := range []Profile{ProfileGeneric58, ProfileStarESC80, ProfileBixolon80, ProfileXprinter58, ProfileRongta80, ProfileSunmi80} {
		if bytes.Contains(built(t, New(nil, profile).NewReceipt()), []byte{gs, '(', 'D'}) {
			t.Fatal("unexpected Epson command")
		}
	}
}

func TestLineBoundaries(t *testing.T) {
	exact(t, job().Text("a").Right("b"), "a\n\x1ba\x02b\n\x1ba\x00")
	exact(t, job().Text("a\r\n").Center("b"), "a\n\x1ba\x01b\n\x1ba\x00")
	exact(t, job().Text("a").Text("").Left("b"), "a\n\x1ba\x00b\n")
	exact(t, job().Text("a").Feed(1).Cut(), "a\x1bd\x01\x1dVB\x00")
	exact(t, job().Text("x").Bold(true).Align(AlignCenter), "x\x1bE\x01\n\x1ba\x01")
	exact(t, job().Text("a").Cut().Text("b").CutFull(), "a\n\x1dVB\x00b\n\x1dVA\x00")
	rejected(t, job().Align(3))
	if got := Preview(built(t, job().Text("a\nb").QR("c").Cut())); got != "a\nb\n[QR: c]\n[CUT]" {
		t.Fatal(got)
	}
	p := New(nil, ProfileStarESC58)
	b := built(t, p.NewReceipt().Text("x").Barcode("{C27646127", CODE128))
	if !bytes.HasPrefix(b, []byte(initBytes+"x\n\x1ba\x01")) || Preview(b) != "x\n[BARCODE: 27646127]\n" {
		t.Fatalf("%x", b)
	}
}

func TestGreekFallbackAndLegacyPages(t *testing.T) {
	for _, p := range []Profile{ProfileGeneric58, ProfileStarESC80, ProfileEpsonTMT88Legacy} {
		for fallback, want := range map[Fallback]string{FallbackTransliterate: "Ellada aO", FallbackReplace: "?????? ??"} {
			raw := built(t, New(nil, p, WithFallback(fallback)).NewReceipt().Text("Ελλάδα αΩ"))
			if got := PreviewWithProfile(raw, p); got != want {
				t.Fatalf("%q want %q", got, want)
			}
		}
	}
	legacy := ProfileEpsonTMT88Legacy
	want := CodepageMap{CP437: 0, CP850: 2, WPC1252: 16, CP866: 17, CP858: 19}
	if !maps.Equal(legacy.CodepageMap, want) || ProfileEpsonTMT88.WithDOSPages().CodepageMap[CP852] != 18 {
		t.Fatal(legacy.CodepageMap)
	}
	rejected(t, New(nil, legacy, WithFallback(FallbackError)).NewReceipt().Text("ő"))
}

func TestForbiddenControls(t *testing.T) {
	for _, profile := range []Profile{ProfileGeneric58, ProfileSunmi80} {
		p := New(nil, profile)
		for _, c := range "\u061c\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069" {
			rejected(t, p.NewReceipt().Text("total "+string(c)+"123"))
			rejected(t, p.NewReceipt().QR("abc"+string(c)))
		}
		for c := rune(0); c <= 0x9f; c++ {
			if unicode.IsControl(c) && c != '\r' && c != '\n' && c != '\t' {
				rejected(t, p.NewReceipt().QR("a"+string(c)+"b"))
			}
		}
		rejected(t, p.NewReceipt().QR("A\x10\x14\x01\x00\x01B"))
		rejected(t, p.NewReceipt().QR("x\x9b"))
		built(t, p.NewReceipt().QR("x\t\n\r€"))
	}
}
