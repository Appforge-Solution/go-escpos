package escpos

import (
	"errors"
	"math/bits"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Fallback is applied only when none of the printer's pages can encode a rune.
type Fallback uint8

const (
	// FallbackTransliterate tries a printable substitute and falls back to a question mark.
	FallbackTransliterate Fallback = iota
	// FallbackReplace prints a question mark for each unsupported character.
	FallbackReplace
	// FallbackError stops the receipt with [ErrUnmappable] on an unsupported character.
	FallbackError
)

// ErrUnmappable indicates a missing glyph in strict mode.
var ErrUnmappable = errors.New("escpos: unsupported character")

type glyph struct {
	pages uint16
	codes [pageLimit]byte
}

var glyphs = func() map[rune]glyph {
	m := make(map[rune]glyph)
	for page, table := range upper {
		for i, c := range table {
			if c == 0 {
				continue
			}
			g := m[c]
			g.pages |= 1 << page
			g.codes[page] = byte(i + 128)
			m[c] = g
		}
	}
	return m
}()

var substitutes = func() map[rune]string {
	m := map[rune]string{'€': "EUR", 'ß': "ss", 'ẞ': "SS", 'Æ': "AE", 'æ': "ae", 'Œ': "OE", 'œ': "oe", '…': "...", ' ': " "}
	for replacement, chars := range map[string]string{
		"\"": "„“”«»", "'": "‘’‚", "-": "–—−", "A": "ÁÀÄÂÃÅĂĄ", "C": "ÇČĆ", "D": "ĐĎ", "E": "ÉÈËÊĚĘ", "G": "Ğ", "I": "ÍÌÎÏİ", "L": "ŁĽĹ", "N": "ÑŃŇ", "O": "ÓÒÔÕÖŐØ", "R": "ŘŔ", "S": "ȘŞŚŠ", "T": "ȚŢŤ", "U": "ÚÙÛÜŰŮ", "Y": "ÝŸ", "Z": "ŹŻŽ",
	} {
		for _, c := range chars {
			m[c] = replacement
			m[unicode.ToLower(c)] = strings.ToLower(replacement)
		}
	}
	for latin, greek := range map[string]string{
		"A": "ΑΆ", "V": "Β", "G": "Γ", "D": "Δ", "E": "ΕΈ", "Z": "Ζ", "I": "ΗΉΙΊΪ", "Th": "Θ",
		"K": "Κ", "L": "Λ", "M": "Μ", "N": "Ν", "X": "Ξ", "O": "ΟΌΩΏ", "P": "Π", "R": "Ρ",
		"S": "Σ", "T": "Τ", "Y": "ΥΎΫ", "F": "Φ", "Ch": "Χ", "Ps": "Ψ",
	} {
		for _, c := range greek {
			m[c], m[unicode.ToLower(c)] = latin, strings.ToLower(latin)
		}
	}
	m['ς'], m['ΐ'], m['ΰ'] = "s", "i", "y"
	m['ı'] = "i"
	return m
}()

// Each string alternates base and composed runes. This covers the accents
// in the printer tables and Romanian comma-below, without a full NFC engine.
var compositions = func() map[[2]rune]rune {
	m := make(map[[2]rune]rune)
	for mark, pairs := range map[rune]string{
		'\u0300': "AÀEÈIÌNǸOÒUÙaàeèiìnǹoòuùÜǛüǜ",
		'\u0301': "AÁCĆEÉGǴIÍLĹNŃOÓRŔSŚUÚYÝZŹaácćeégǵiílĺnńoórŕsśuúyýzź¨΅ÅǺÆǼØǾÜǗåǻæǽøǿüǘΑΆΕΈΗΉΙΊΟΌΥΎΩΏαάεέηήιίοόυύωώϊΐϋΰГЃКЌгѓкќ",
		'\u0302': "AÂCĈEÊGĜHĤIÎJĴOÔSŜUÛWŴYŶaâcĉeêgĝhĥiîjĵoôsŝuûwŵyŷ",
		'\u0303': "AÃIĨNÑOÕUŨaãiĩnñoõuũ",
		'\u0304': "AĀEĒIĪOŌUŪaāeēiīoōuūÄǞÆǢÜǕäǟæǣüǖ",
		'\u0306': "AĂEĔGĞIĬOŎUŬaăeĕgğiĭoŏuŭИЙУЎийуў",
		'\u0307': "CĊEĖGĠIİZŻcċeėgġzż",
		'\u0308': "AÄEËIÏOÖUÜYŸaäeëiïoöuüyÿΙΪΥΫιϊυϋІЇЕЁеёії",
		'\u030a': "AÅUŮaåuů",
		'\u030b': "OŐUŰoőuű",
		'\u030c': "AǍCČDĎEĚGǦIǏKǨLĽNŇOǑRŘSŠTŤUǓZŽaǎcčdďeěgǧiǐjǰkǩlľnňoǒrřsštťuǔzžÜǙüǚ",
		'\u0326': "SȘTȚsștț",
		'\u0327': "CÇGĢKĶLĻNŅRŖSŞTŢcçgģkķlļnņrŗsştţ",
		'\u0328': "AĄEĘIĮOǪUŲaąeęiįoǫuųŌǬōǭ",
	} {
		var base rune
		for _, c := range pairs {
			if base == 0 {
				base = c
			} else {
				m[[2]rune{base, mark}] = c
				base = 0
			}
		}
	}
	return m
}()

func normalizeText(s string) string {
	if strings.ContainsAny(s, "\r\t") {
		s = strings.ReplaceAll(s, "\r\n", "\n")
		s = strings.ReplaceAll(s, "\r", "\n")
		s = strings.ReplaceAll(s, "\t", " ")
	}
	var out []rune
	for i, c := range s {
		if c >= '\u0300' && c <= '\u0328' && i > 0 {
			if out == nil {
				out = []rune(s[:i])
			}
			if combined := compositions[[2]rune{out[len(out)-1], c}]; combined != 0 {
				out[len(out)-1] = combined
				continue
			}
		}
		if out != nil {
			out = append(out, c)
		}
	}
	if out == nil {
		return s
	}
	return string(out)
}

var cedilla = map[rune]rune{'ș': 'ş', 'Ș': 'Ş', 'ț': 'ţ', 'Ț': 'Ţ'}

func forbiddenControl(c rune) bool {
	return unicode.Is(unicode.Bidi_Control, c) || (unicode.IsControl(c) && c != '\n' && c != '\r' && c != '\t')
}

// prepare resolves fallbacks before layout. Embedded control bytes could
// otherwise turn untrusted item descriptions into printer instructions.
func (r *Receipt) prepare(s string) string {
	if r.failed() {
		return ""
	}
	if len(s) > 1<<20 || !utf8.ValidString(s) {
		r.fail(errors.New("escpos: invalid UTF-8 or text exceeds 1 MiB"))
		return ""
	}
	s = normalizeText(s)
	var b strings.Builder
	start := 0
	for i, c := range s {
		if forbiddenControl(c) {
			r.fail(errors.New("escpos: unexpected control character"))
			return ""
		}
		if c < 128 || r.p.profile.UTF8 {
			continue
		}
		// CP437 has isolated Greek math symbols. In fallback modes treat the
		// whole script consistently when neither Greek text page is installed.
		greekFallback := r.p.fallback != FallbackError && r.p.pages&(1<<CP737|1<<WPC1253) == 0 && unicode.Is(unicode.Greek, c)
		if !greekFallback && glyphs[c].pages&r.p.pages != 0 {
			continue
		}
		if r.p.fallback == FallbackError {
			r.fail(ErrUnmappable)
			return ""
		}
		replacement := "?"
		if r.p.fallback == FallbackTransliterate {
			if alt := cedilla[c]; alt != 0 && glyphs[alt].pages&r.p.pages != 0 {
				replacement = string(alt)
			} else if substitutes[c] != "" {
				replacement = substitutes[c]
			}
		}
		b.WriteString(s[start:i])
		b.WriteString(replacement)
		start = i + utf8.RuneLen(c)
	}
	if start == 0 {
		return s
	}
	b.WriteString(s[start:])
	return b.String()
}

// encode keeps the current page until a switch is necessary. Intersect
// candidates to find the longest encodable prefix for the next page.
// Each run is scanned at most twice, even on long mixed-script lines.
func (r *Receipt) encode(s string) {
	if r.err != nil {
		return
	}
	if r.p.profile.UTF8 {
		r.buf = append(r.buf, s...)
		return
	}
	for i, c := range s {
		if c < 128 {
			r.buf = append(r.buf, byte(c))
			continue
		}
		g := glyphs[c]
		if g.pages&(1<<r.page) == 0 {
			pages := g.pages & r.p.pages
			for _, next := range s[i:] {
				if pages&(pages-1) == 0 {
					break
				}
				if next < 128 {
					continue
				}
				intersection := pages & glyphs[next].pages
				if intersection == 0 {
					break
				}
				pages = intersection
			}
			r.page = Codepage(bits.TrailingZeros16(pages))
			r.emit(esc, 't', r.p.profile.CodepageMap[r.page])
		}
		r.emit(g.codes[r.page])
	}
}
