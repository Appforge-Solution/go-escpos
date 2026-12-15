package escpos

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/color"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

func TestPNGAndChunking(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 9, 3))
	img.Set(0, 0, color.Black)
	img.Set(8, 0, color.Black)
	img.Set(7, 1, color.Black)
	img.SetNRGBA(1, 2, color.NRGBA{A: 255})
	var src bytes.Buffer
	if err := png.Encode(&src, img); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "logo.png")
	if err := os.WriteFile(path, src.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	p := New(nil, ProfileGeneric58.WithRasterChunkHeight(2))
	for _, d := range []Dither{DitherFloydSteinberg, DitherAtkinson, DitherThreshold} {
		r := p.NewReceipt().ImageFile(path, WithDither(d))
		exact(t, r, "\x1ba\x01\x1dv0\x00\x02\x00\x02\x00\x80\x80\x01\x00"+
			"\x1dv0\x00\x02\x00\x01\x00\x40\x00\x1ba\x00")
		if Preview(built(t, r)) != "[IMAGE 16x3]\n" {
			t.Fatal("strip merging")
		}
	}
}

func TestDiffusion(t *testing.T) {
	img := image.NewGray(image.Rect(-5, 17, 3, 21))
	for i := range img.Pix {
		img.Pix[i] = byte(i%8*32 + 16)
	}
	for d, want := range [][]byte{{0xe8, 0xd2, 0xe8, 0xd4}, {0xe0, 0xf8, 0xc8, 0xe0}, {0xf0, 0xf0, 0xf0, 0xf0}} {
		r := New(nil, ProfileGeneric58.WithRasterChunkHeight(2)).NewReceipt().Image(img, WithDither(Dither(d)))
		data := built(t, r)[len(initBytes):]
		got := []byte{data[11], data[12], data[21], data[22]}
		if !bytes.Equal(got, want) {
			t.Fatalf("dither %d: %x want %x", d, got, want)
		}
	}
}

func TestLegacy(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 8, 25))
	for _, y := range []int{0, 7, 9, 18, 24} {
		img.Set(0, y, color.Black)
	}
	r := job().Image(img, WithImageMode(ImageModeESCStar), WithImageAlignment(AlignRight))
	zero := string(make([]byte, 21))
	exact(t, r, "\x1ba\x02\x1b3\x18\x1b*!\x08\x00\x81\x40\x20"+zero+"\n\x1b*!\x08\x00\x80\x00\x00"+zero+"\n\x1b2\x1ba\x00")
	if Preview(built(t, r)) != "[IMAGE 8x48]\n" {
		t.Fatal("legacy preview")
	}
}

func TestScaleAndJPEG(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 768, 240))
	var data bytes.Buffer
	if err := jpeg.Encode(&data, img, nil); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		p    Profile
		want string
	}{{ProfileXprinter58, "[IMAGE 384x120]\n"}, {ProfileEpsonTM80, "[IMAGE 576x180]\n"}, {ProfileEpsonTMT88, "[IMAGE 512x160]\n"}} {
		if got := Preview(built(t, New(nil, tc.p).NewReceipt().ImageBytes(data.Bytes()))); got != tc.want {
			t.Fatal(got)
		}
	}
	if got := Preview(built(t, job().Image(img, MaxWidthDots(98)))); got != "[IMAGE 104x31]\n" {
		t.Fatal(got)
	}
	alpha := image.NewNRGBA(image.Rect(0, 0, 2, 1))
	alpha.SetNRGBA(0, 0, color.NRGBA{A: 128})
	for _, tc := range []struct {
		threshold int
		want      byte
	}{{127, 0}, {128, 128}, {255, 128}} {
		raw := built(t, job().Image(alpha, WithDither(DitherThreshold), WithThreshold(tc.threshold)))
		if raw[len(epsonInit)+11] != tc.want {
			t.Fatalf("alpha %x", raw)
		}
	}
}

func TestImageRejection(t *testing.T) {
	rejected(t, job().Image(&image.Gray{Rect: image.Rect(0, 0, 1, 1)}))
	var buf bytes.Buffer
	img := image.NewGray(image.Rect(0, 0, 2, 2))
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	bad := buf.Bytes()
	rejected(t, job().ImageBytes(bad[:len(bad)-6]))
	binary.BigEndian.PutUint32(bad[16:], 65535)
	binary.BigEndian.PutUint32(bad[20:], 65535)
	binary.BigEndian.PutUint32(bad[29:], crc32.ChecksumIEEE(bad[12:29]))
	if _, err := png.DecodeConfig(bytes.NewReader(bad)); err != nil {
		t.Fatal("bad fixture", err)
	}
	var empty *image.RGBA
	for _, r := range []*Receipt{job().ImageBytes(bad), job().ImageBytes(nil), job().ImageBytes(make([]byte, maxImageBytes+1)), job().ImageFile("missing"), job().Image(nil), job().Image(empty), job().Image(image.NewUniform(color.White)), job().Image(&image.Gray{}), job().Image(img, nil), job().Image(img, WithDither(3)), job().Image(img, WithImageMode(3)), job().Image(img, MaxWidthDots(-1)), job().Image(img, WithImageAlignment(3)), job().Image(img, WithThreshold(256))} {
		rejected(t, r)
	}
}

func TestBandPitch(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 8, 48))
	for _, tc := range []struct {
		p    Profile
		feed byte
	}{
		{ProfileStarESC58, 43}, {ProfileStarESC80, 43}, {ProfileEpsonTMT88, 48}, {ProfileBixolon80, 48},
		{ProfileEpsonTMT20, 24}, {ProfileGeneric58, 24},
	} {
		raw := built(t, New(nil, tc.p).NewReceipt().Image(img, WithImageMode(ImageModeESCStar)))
		if !bytes.HasPrefix(raw, append([]byte(testInit(tc.p)), esc, 'a', 1, esc, '3', tc.feed)) ||
			bytes.Count(raw, []byte{esc, '*', 33}) != 2 || !bytes.HasSuffix(raw, []byte{'\n', esc, '2', esc, 'a', 0}) {
			t.Fatalf("want feed %d and restore, got %x", tc.feed, raw)
		}
	}
}

func TestRealtimeImages(t *testing.T) {
	for _, tc := range []struct {
		mode          ImageMode
		width, height int
		payload, want []byte
	}{
		{ImageModeGSv0, 40, 1, []byte{16, 20, 1, 0, 1}, []byte{17, 20, 1, 0, 1}},
		{ImageModeESCStar, 1, 24, []byte{16, 20, 1}, []byte{17, 20, 1}},
		{ImageModeGSv0, 72, 1, []byte{16, 4, 4, 16, 5, 0, 16, 20, 8}, []byte{17, 4, 4, 17, 5, 0, 17, 20, 8}},
		// The last one or two dimension bytes start a command. Keep them intact.
		{ImageModeGSv0, 8, 4096, []byte{4, 1}, []byte{132, 1}},
		{ImageModeGSv0, 8, 1040, []byte{1}, []byte{129}},
		{ImageModeESCStar, 4096, 24, []byte{5, 0}, []byte{133, 0}},
		{ImageModeESCStar, 1040, 24, []byte{1}, []byte{129}},
	} {
		img := image.NewNRGBA(image.Rect(0, 0, tc.width, tc.height))
		for bit := 0; bit < len(tc.payload)*8; bit++ {
			if tc.payload[bit/8]&(0x80>>(bit%8)) == 0 {
				continue
			}
			x, y := bit%tc.width, bit/tc.width
			if tc.mode == ImageModeESCStar {
				x, y = bit/24, bit%24
			}
			img.Set(x, y, color.Black)
		}
		p := ProfileStarESC58.WithRasterChunkHeight(65535)
		p.WidthDots = 8192
		b := built(t, New(nil, p).NewReceipt().Text("x").Image(img, WithImageMode(tc.mode), WithDither(DitherThreshold)))
		prefix := []byte(initBytes + "x\n\x1ba\x01")
		if tc.mode == ImageModeESCStar {
			prefix = append(prefix, esc, '3', 43, esc, '*', 33, byte(tc.width), byte(tc.width>>8))
		} else {
			prefix = append(prefix, gs, 'v', '0', 0, byte(tc.width/8), 0, byte(tc.height), byte(tc.height>>8))
		}
		if !bytes.HasPrefix(b, append(prefix, tc.want...)) || bytes.Contains(b, []byte{16, 20, 1}) {
			t.Fatalf("%dx%d: %x", tc.width, tc.height, b[:min(36, len(b))])
		}
	}
}

func TestExactColumnWidth(t *testing.T) {
	img := image.NewGray(image.Rect(0, 0, 41, 24))
	for _, units := range []byte{0, 24, 43, 48, 255} {
		p := ProfileGeneric80
		p.BandFeedUnits = units
		b := built(t, New(nil, p).NewReceipt().Image(img, WithImageMode(ImageModeESCStar)))
		if !bytes.Contains(b, []byte{esc, '3', units, esc, '*', 33, 41, 0}) || Preview(b) != "[IMAGE 41x24]\n" {
			t.Fatalf("%x", b)
		}
	}
}
