// Package escpos builds, previews and prints ESC/POS receipts.
package escpos

import (
	"errors"
	"fmt"
	"maps"
)

// CodepageMap maps each supported character set to its ESC t parameter.
type CodepageMap map[Codepage]byte

// QRMode selects the native Model 2 command family.
type QRMode uint8

const (
	// QREpsonGSK selects the Epson GS ( k QR commands.
	QREpsonGSK QRMode = iota
	// QRStarESCGy selects the Star ESC GS y QR commands.
	QRStarESCGy
	// QRNone disables native QR printing.
	QRNone
)

// BuzzerMode selects a supported buzzer command.
type BuzzerMode uint8

const (
	// BuzzerNone marks the buzzer as unsupported.
	BuzzerNone BuzzerMode = iota
	// BuzzerESCB selects the ESC B buzzer command.
	BuzzerESCB
	// BuzzerStarBEL selects the Star BEL buzzer command.
	BuzzerStarBEL
)

// Profile describes a printer in its currently configured emulation.
// Treat the built-in profiles and their maps as read-only.
type Profile struct {
	WidthMM, WidthDots int
	ColumnsA, ColumnsB int
	CodepageMap        CodepageMap
	UTF8               bool
	RasterChunkHeight  int
	ImageMode          ImageMode
	BandFeedUnits      uint8 // ESC 3 units per 24-dot ESC * mode 33 band
	EpsonRealtimeGuard bool  // send GS ( D after reset
	QRMode             QRMode
	BuzzerMode         BuzzerMode
	SunmiEncoding      bool // select single-byte or UTF-8 mode explicitly after ESC @
}

func common() CodepageMap {
	return CodepageMap{CP437: 0, CP850: 2, WPC1252: 16, CP866: 17, CP852: 18, CP858: 19}
}

func profile(mm int, buzzer BuzzerMode) Profile {
	return Profile{CodepageMap: common(), RasterChunkHeight: 128, BandFeedUnits: 24, BuzzerMode: buzzer}.WithWidthMM(mm)
}

func epson(mm int) Profile {
	p := profile(mm, BuzzerNone)
	p.EpsonRealtimeGuard = true
	maps.Copy(p.CodepageMap, CodepageMap{CP857: 13, CP737: 14, ISO8859_2: 39, WPC1250: 45, WPC1251: 46, WPC1253: 47, WPC1254: 48, WPC1257: 51})
	return p
}

func tmT88() Profile {
	p := epson(80)
	p.WidthDots, p.ColumnsA, p.ColumnsB = 512, 42, 56
	p.BandFeedUnits = 48
	return p
}

func legacyT88() Profile {
	p := tmT88()
	p.CodepageMap = CodepageMap{CP437: 0, CP850: 2, WPC1252: 16, CP866: 17, CP858: 19}
	return p
}

func star(mm int) Profile {
	p := profile(mm, BuzzerNone)
	p.QRMode, p.BandFeedUnits = QRNone, 43
	return p
}

func bixolon(mm int) Profile {
	p := profile(mm, BuzzerNone)
	p.BandFeedUnits = 48
	maps.Copy(p.CodepageMap, CodepageMap{WPC1253: 24, WPC1254: 25, WPC1257: 26, WPC1251: 28, CP737: 29, CP857: 37, WPC1250: 47})
	return p
}

func rongta(mm int) Profile {
	p := profile(mm, BuzzerESCB).WithRasterChunkHeight(24)
	maps.Copy(p.CodepageMap, CodepageMap{WPC1251: 6, CP866: 7, WPC1253: 17, CP737: 24, WPC1257: 25, CP857: 29, WPC1250: 30, WPC1254: 32, ISO8859_2: 36})
	return p
}

func sunmi(mm int) Profile {
	p := profile(mm, BuzzerNone)
	p.CodepageMap[CP857], p.CodepageMap[CP737] = 13, 14
	p.UTF8, p.SunmiEncoding = true, true
	return p
}

// Epson extended Windows slots 45–51 target TM-T20II+ and TM-T88V+.
// For TM-T88IV use ProfileEpsonTMT88.WithDOSPages() and check the self-test.
var (
	// ProfileEpsonTMT20 targets TM-T20II/III in 80 mm, 576-dot, 48/64-column mode.
	ProfileEpsonTMT20 = epson(80)
	// ProfileEpsonTMT88 targets TM-T88V/VI/VII in 80 mm, 512-dot, 42/56-column mode.
	ProfileEpsonTMT88 = tmT88()
	// ProfileEpsonTMT88Legacy omits slot 18 (Hebrew CP862 on TM-T88III).
	ProfileEpsonTMT88Legacy = legacyT88()
	// ProfileEpsonTM80 retains the TM-T20 geometry and table for compatibility.
	ProfileEpsonTM80 = ProfileEpsonTMT20.clone()
	// ProfileEpsonTM58 targets Epson TM printers configured for 58 mm paper.
	ProfileEpsonTM58 = epson(58)
)

// Presets assume ESC/POS emulation. Sunmi explicitly selects UTF-8 by default.
var (
	// ProfileStarESC80 targets Star ESC/POS emulation on 80 mm paper without native QR.
	ProfileStarESC80 = star(80)
	// ProfileStarESC58 targets Star ESC/POS emulation on 58 mm paper without native QR.
	ProfileStarESC58 = star(58)
	// ProfileStar80 and ProfileStar58 also target the TSP100 ESC/POS emulator.
	ProfileStar80 = ProfileStarESC80.clone()
	// ProfileStar58 is a copy of [ProfileStarESC58] for the TSP100 ESC/POS emulator.
	ProfileStar58 = ProfileStarESC58.clone()
	// ProfileBixolon80 uses Bixolon character tables and band spacing for 80 mm paper.
	ProfileBixolon80 = bixolon(80)
	// ProfileBixolon58 uses Bixolon character tables and band spacing for 58 mm paper.
	ProfileBixolon58 = bixolon(58)
	// ProfileXprinter80 targets 80 mm Xprinter printers with 24-row raster chunks.
	ProfileXprinter80 = profile(80, BuzzerESCB).WithRasterChunkHeight(24)
	// ProfileXprinter58 targets 58 mm Xprinter printers with 24-row raster chunks.
	ProfileXprinter58 = profile(58, BuzzerESCB).WithRasterChunkHeight(24)
	// ProfileRongta80 uses Rongta character tables for 80 mm paper.
	ProfileRongta80 = rongta(80)
	// ProfileRongta58 uses Rongta character tables for 58 mm paper.
	ProfileRongta58 = rongta(58)
	// ProfileSunmi80 selects UTF-8 on 80 mm Sunmi printers.
	ProfileSunmi80 = sunmi(80)
	// ProfileSunmi58 selects UTF-8 on 58 mm Sunmi printers.
	ProfileSunmi58 = sunmi(58)
	// ProfileGeneric80 uses common ESC/POS character tables for 80 mm paper.
	ProfileGeneric80 = profile(80, BuzzerESCB).WithRasterChunkHeight(24)
	// ProfileGeneric58 uses common ESC/POS character tables for 58 mm paper.
	ProfileGeneric58 = profile(58, BuzzerESCB).WithRasterChunkHeight(24)
)

func (p Profile) clone() Profile { p.CodepageMap = maps.Clone(p.CodepageMap); return p }

// WithDOSPages restricts a copy to the common DOS pages already present.
// For TM-T88IV+ this retains CP852 and CP858. Use ProfileEpsonTMT88Legacy for II/III.
func (p Profile) WithDOSPages() Profile {
	p = p.clone()
	maps.DeleteFunc(p.CodepageMap, func(c Codepage, _ byte) bool {
		return c != CP437 && c != CP850 && c != CP866 && c != CP852 && c != CP858
	})
	return p
}

// WithWidthMM selects the default head width and font metrics for 58 or 80 mm paper.
// Re-selecting the current width preserves the model's specific geometry.
func (p Profile) WithWidthMM(mm int) Profile {
	p = p.clone()
	if p.WidthMM == mm && p.WidthDots > 0 && (mm == 58 || mm == 80) {
		return p
	}
	p.WidthMM = mm
	switch mm {
	case 58:
		p.WidthDots, p.ColumnsA, p.ColumnsB = 384, 32, 42
	case 80:
		p.WidthDots, p.ColumnsA, p.ColumnsB = 576, 48, 64
	default:
		p.WidthDots = 0
	}
	return p
}

// WithCodepageIndex assigns a firmware-specific page index on a copy.
func (p Profile) WithCodepageIndex(c Codepage, index byte) Profile {
	p = p.clone()
	if p.CodepageMap == nil {
		p.CodepageMap = make(CodepageMap)
	}
	p.CodepageMap[c] = index
	return p
}

// WithRasterChunkHeight sets the maximum rows per GS v 0 command.
func (p Profile) WithRasterChunkHeight(rows int) Profile {
	p.RasterChunkHeight = rows
	return p.clone()
}

// WithUTF8 selects passthrough for a printer already configured to accept UTF-8.
func (p Profile) WithUTF8(enabled bool) Profile { p.UTF8 = enabled; return p.clone() }

func (p Profile) validate() error {
	if p.WidthMM != 58 && p.WidthMM != 80 && (p.WidthMM != 0 || p.WidthDots == 0) {
		return fmt.Errorf("escpos: invalid paper width %d mm (expected 58 or 80)", p.WidthMM)
	}
	if p.QRMode > QRNone || p.BuzzerMode > BuzzerStarBEL {
		return errors.New("escpos: invalid QR mode or buzzer mode")
	}
	if p.WidthDots < 8 || p.WidthDots > 8192 || p.WidthDots%8 != 0 ||
		p.ColumnsA < 1 || p.ColumnsB < 1 || p.ColumnsA > p.WidthDots || p.ColumnsB > p.WidthDots ||
		p.RasterChunkHeight < 1 || p.RasterChunkHeight > 65535 || p.ImageMode > ImageModeESCStar {
		return errors.New("escpos: invalid profile geometry or image mode")
	}
	var used [256]bool
	for c, n := range p.CodepageMap {
		if c == 0 || c >= pageLimit || used[n] {
			return errors.New("escpos: unknown page or duplicate ESC t index")
		}
		used[n] = true
	}
	return nil
}
