package escpos

import (
	"bytes"
	"encoding/binary"
	"errors"
	"image"
	"image/jpeg"
	"image/png"
	"io"
	"math"
	"os"
)

// ImageMode selects the raster transport.
type ImageMode uint8

const (
	// ImageModeGSv0 sends raster rows with the GS v 0 command.
	ImageModeGSv0 ImageMode = iota
	// ImageModeESCStar sends 24-dot bands with the ESC * command.
	ImageModeESCStar
)

// Dither chooses the conversion from grayscale to black dots.
type Dither uint8

const (
	// DitherFloydSteinberg distributes quantization error using Floyd–Steinberg weights.
	DitherFloydSteinberg Dither = iota
	// DitherAtkinson uses Atkinson error diffusion.
	DitherAtkinson
	// DitherThreshold compares each pixel to the threshold without error diffusion.
	DitherThreshold
)

type imageSettings struct {
	width, threshold int
	align            Alignment
	mode             ImageMode
	dither           Dither
}

// ImageOption customizes one image.
type ImageOption func(*imageSettings)

// MaxWidthDots limits the logo width within the printable area. Small images retain their size.
func MaxWidthDots(n int) ImageOption { return func(o *imageSettings) { o.width = n } }

// WithImageAlignment selects horizontal justification. The default is centered.
func WithImageAlignment(a Alignment) ImageOption { return func(o *imageSettings) { o.align = a } }

// WithImageMode overrides the profile's image command.
func WithImageMode(m ImageMode) ImageOption { return func(o *imageSettings) { o.mode = m } }

// WithDither selects an error diffusion or threshold algorithm.
func WithDither(d Dither) ImageOption { return func(o *imageSettings) { o.dither = d } }

// WithThreshold sets the black/white cutoff, 0..255. Defaults to 128.
func WithThreshold(n int) ImageOption { return func(o *imageSettings) { o.threshold = n } }

const (
	maxImageBytes = 16 << 20
	maxPixels     = 16 << 20
)

var errImage = errors.New("escpos: invalid or oversized image")

func validDimensions(w, h int) bool {
	return w > 0 && h > 0 && w <= 65535 && h <= 65535 && w <= maxPixels/h
}

// ImageFile reads a bounded PNG or JPEG file now, before Print.
func (r *Receipt) ImageFile(path string, opts ...ImageOption) *Receipt {
	if r.failed() {
		return r
	}
	f, err := os.Open(path)
	if err != nil {
		return r.fail(err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxImageBytes+1))
	if err != nil {
		return r.fail(err)
	}
	return r.ImageBytes(data, opts...)
}

// ImageBytes checks the header and pixel budget before decoding a PNG or JPEG.
func (r *Receipt) ImageBytes(data []byte, opts ...ImageOption) *Receipt {
	if r.failed() {
		return r
	}
	if len(data) > maxImageBytes {
		return r.fail(errImage)
	}
	// Avoid invoking unrelated codecs registered globally by the application.
	config, decode := png.DecodeConfig, png.Decode
	if bytes.HasPrefix(data, []byte{0xff, 0xd8}) {
		config, decode = jpeg.DecodeConfig, jpeg.Decode
	}
	cfg, err := config(bytes.NewReader(data))
	if err != nil || !validDimensions(cfg.Width, cfg.Height) {
		return r.fail(errImage)
	}
	img, err := decode(bytes.NewReader(data))
	if err != nil {
		return r.fail(errImage)
	}
	return r.Image(img, opts...)
}

// Image composites over white paper, scales down, dithers and packs MSB-first.
func (r *Receipt) Image(img image.Image, opts ...ImageOption) (result *Receipt) {
	if r.failed() {
		return r
	}
	if nilValue(img) {
		return r.fail(errImage)
	}
	p := r.p.profile
	o := imageSettings{width: p.WidthDots, threshold: 128, align: AlignCenter, mode: p.ImageMode}
	for _, opt := range opts {
		if opt == nil {
			return r.fail(errImage)
		}
		opt(&o)
	}
	// An image supplied by the caller may have inconsistent bounds and
	// pixel storage. Convert panics from Bounds or At into a builder error.
	defer func() {
		if recover() != nil {
			result = r.fail(errImage)
		}
	}()
	b := img.Bounds()
	if !validDimensions(b.Dx(), b.Dy()) || b.Empty() || o.width <= 0 ||
		o.align > AlignRight || o.mode > ImageModeESCStar ||
		o.dither > DitherThreshold || o.threshold < 0 || o.threshold > 255 {
		return r.fail(errImage)
	}
	w := min(b.Dx(), p.WidthDots, o.width)
	h := max(1, (b.Dy()*w+b.Dx()/2)/b.Dx())
	stride := (w + 7) / 8
	dots := raster(img, b, w, h, stride, o)
	r.Align(o.align)
	if o.mode == ImageModeESCStar {
		r.bitImage(dots, stride, w, h)
	} else {
		for y := 0; y < h; {
			rows := min(p.RasterChunkHeight, h-y)
			r.emit(gs, 'v', '0', 0)
			r.word(stride)
			r.word(rows)
			start := len(r.buf)
			r.emit(dots[y*stride : (y+rows)*stride]...)
			r.protectBand(start)
			y += rows
		}
	}
	return r.Align(AlignLeft)
}

func (r *Receipt) word(n int) { r.buf = binary.LittleEndian.AppendUint16(r.buf, uint16(n)) }

// Include both trailing dimension bytes. If DLE is in the header, flip
// the high bit of the first data byte to invalidate the opcode or argument.
// Otherwise flip the low bit of DLE. Neither change creates another match.
func (r *Receipt) protectBand(start int) {
	for pos := start - 2; ; {
		i := realtimeIndex(r.buf[pos:])
		if i < 0 {
			return
		}
		pos += i
		if pos < start {
			r.buf[start] ^= 0x80
		} else {
			r.buf[pos] ^= 1
		}
		pos += 3
	}
}

// ESC * mode 33 consumes three vertical bytes per column. ESC 3 measures
// motion units, so a 180 dpi band at 1/360 inch per unit needs 48 units.
// Each LF advances one band. ESC 2 restores default line spacing.
func (r *Receipt) bitImage(dots []byte, stride, w, h int) {
	r.emit(esc, '3', r.p.profile.BandFeedUnits)
	for y := 0; y < h; y += 24 {
		r.emit(esc, '*', 33)
		r.word(w)
		start := len(r.buf)
		for x := 0; x < w; x++ {
			for k := 0; k < 24; k += 8 {
				var v byte
				for i := 0; i < 8 && y+k+i < h; i++ {
					if dots[(y+k+i)*stride+x/8]&(0x80>>(x%8)) != 0 {
						v |= 0x80 >> i
					}
				}
				r.emit(v)
			}
		}
		r.protectBand(start)
		r.emit('\n')
	}
	r.emit(esc, '2')
}

// Three rolling rows preserve diffusion across strip boundaries without
// allocating a second full-size floating point image.
func raster(img image.Image, b image.Rectangle, w, h, stride int, o imageSettings) []byte {
	out := make([]byte, stride*h)
	cur, next, far := make([]float64, w+4), make([]float64, w+4), make([]float64, w+4)
	sx, sy := float64(b.Dx())/float64(w), float64(b.Dy())/float64(h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			i := x + 2
			v := sample(img, b, x, y, sx, sy) + cur[i]
			if v < float64(o.threshold) {
				out[y*stride+x/8] |= 0x80 >> (x % 8)
			} else {
				v -= 255
			}
			switch o.dither {
			case DitherFloydSteinberg:
				e := v / 16
				cur[i+1] += 7 * e
				next[i-1] += 3 * e
				next[i] += 5 * e
				next[i+1] += e
			case DitherAtkinson:
				e := v / 8
				cur[i+1] += e
				cur[i+2] += e
				next[i-1] += e
				next[i] += e
				next[i+1] += e
				far[i] += e
			}
		}
		cur, next, far = next, far, cur
		clear(far)
	}
	return out
}

// Area averaging includes fractional source pixels at the edges of a sample.
// RGBA returns premultiplied components, so add the uncovered paper once.
func sample(img image.Image, b image.Rectangle, x, y int, sx, sy float64) float64 {
	x0, x1 := float64(x)*sx, float64(x+1)*sx
	y0, y1 := float64(y)*sy, float64(y+1)*sy
	var sum float64
	for j := int(y0); j < min(int(math.Ceil(y1)), b.Dy()); j++ {
		dy := min(float64(j+1), y1) - max(float64(j), y0)
		for i := int(x0); i < min(int(math.Ceil(x1)), b.Dx()); i++ {
			dx := min(float64(i+1), x1) - max(float64(i), x0)
			red, green, blue, a := img.At(b.Min.X+i, b.Min.Y+j).RGBA()
			luma := float64(299*red+587*green+114*blue)/1000 + float64(65535-a)
			sum += luma * dx * dy
		}
	}
	return sum / (sx * sy * 257)
}
