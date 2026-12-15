# go-escpos

[![CI](https://github.com/Appforge-Solution/go-escpos/actions/workflows/ci.yml/badge.svg)](https://github.com/Appforge-Solution/go-escpos/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/Appforge-Solution/go-escpos.svg)](https://pkg.go.dev/github.com/Appforge-Solution/go-escpos)
[![Go 1.25+](https://img.shields.io/badge/Go-1.25%2B-00ADD8.svg)](go.mod)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

Print a receipt in five lines with Go 1.25+ and the standard library. Inside a function returning `error`, use the printer’s address and paper width.

```go
p, err := escpos.ConnectTCP("192.0.2.50:9100", escpos.ProfileEpsonTMT20)
if err != nil { return err }
defer p.Close()
return p.NewReceipt().Title("Bistro Alpha").Rule().
    KeyValue("Kürtőskalács", "1 850 Ft").Feed(3).Cut().Print()
```

```sh
go get github.com/Appforge-Solution/go-escpos
```

The example address is reserved for documentation. For a hardware-free first run, start with the preview below.

## Preview a receipt in a test

```go
profile := escpos.ProfileXprinter58
p := escpos.New(nil, profile)
raw, err := p.NewReceipt().Line("Árvíztűrő tükörfúrógép €").
    QR("https://example.org/42").Cut().Bytes()
if err != nil { return err }
fmt.Println(escpos.PreviewWithProfile(raw, profile))
```

```text
Árvíztűrő tükörfúrógép €
[QR: https://example.org/42]
[CUT]
```

`Bytes()` returns an independent snapshot without sending it. `Preview(raw)` assumes Epson page numbers and recognizes UTF-8 before the first page selection. Use `PreviewWithProfile` for custom and vendor mappings. The decoder reads this package’s commands, merges adjacent raster strips into markers like `[IMAGE 384x120]`, and stops at unsupported or truncated commands with `[INVALID]`. It shows logical lines, byte-padded raster widths and exact column widths with band-padded heights. Literal brackets, backslashes and nonprinting characters are escaped, including line breaks inside QR and barcode labels. Output is capped at 1 MiB and 10,000 lines with a `[TRUNCATED]` marker. Test styles, device commands and symbol settings with byte comparisons.

## A complete receipt

```go
package checkout

import (
    "context"
    "time"

    "github.com/Appforge-Solution/go-escpos"
)

func PrintReceipt(ctx context.Context, address string) error {
    p, err := escpos.ConnectTCPContext(ctx, address, escpos.ProfileEpsonTMT20,
        escpos.WithConnectTimeout(3*time.Second),
        escpos.WithWriteTimeout(10*time.Second))
    if err != nil {
        return err
    }
    defer p.Close()

    return p.NewReceipt().
        ImageFile("logo.png", escpos.MaxWidthDots(320)).
        Title("Bistro Alpha").
        Center("1054 Budapest, Example u. 1.").
        Rule().
        KeyValue("Espresso", "990 Ft").
        KeyValue("Kürtőskalács (fahéjas)", "1 850 Ft").
        Rule().
        Bold(true).KeyValue("ÖSSZESEN", "2 840 Ft").Bold(false).
        Center("Köszönjük! • Vielen Dank!").
        Line("Ajándékkártya / Gutschein 10 €").
        QR("https://example.org/receipt/42").
        Feed(3).Cut().PrintContext(ctx)
}
```

Each receipt starts with `ESC @` followed by `ESC R 0` to select the US ASCII international set. A builder retains its first validation error. `Bytes()`, `Print()` and `PrintContext(ctx)` report it, and an invalid job writes nothing. Image files are read during construction. Each successful call to `Print()` submits another copy.

Before returning bytes or writing a job, the library scans the complete stream, including command boundaries and `Raw`, for the real-time command sequences listed in [SECURITY.md](SECURITY.md). Any remaining match fails the job with `ErrRealtimeCollision`. Image bands can change by one dot per collision. Numeric Code128 switches subsets to preserve the digits. Epson presets also send [`GS ( D`](https://download4.epson.biz/sec_pubs/pos/reference_en/escpos/gs_lparen_cd.html) after reset to disable real-time drawer pulses and power-off on supporting devices. Explicit `OpenCashDrawer` still uses `ESC p`.

## Select a printer

| 58 mm | 80 mm | Model or emulation | Rows per raster strip |
| --- | --- | --- | ---: |
| `ProfileEpsonTM58` | `ProfileEpsonTMT20` (also `ProfileEpsonTM80`) | TM-T20II/III, 576 dots and 48/64 columns at 80 mm | 128 |
| — | `ProfileEpsonTMT88` | TM-T88V/VI/VII, 512 dots and 42/56 columns | 128 |
| — | `ProfileEpsonTMT88Legacy` | TM-T88II/III, 512 dots, no slot 18 | 128 |
| `ProfileStarESC58` (also `ProfileStar58`) | `ProfileStarESC80` (also `ProfileStar80`) | Star TSP100 ESC/POS emulation, native QR and beep disabled | 128 |
| `ProfileBixolon58` | `ProfileBixolon80` | SRP-350plusIII table, check SRP-330 firmware | 128 |
| `ProfileXprinter58` | `ProfileXprinter80` | Common Xprinter, ZJiang and Netum pages | 24 |
| `ProfileRongta58` | `ProfileRongta80` | RP326/RP332 table, CP866 at 7 and Greek Windows-1253 at 17 | 24 |
| `ProfileSunmi58` | `ProfileSunmi80` | Sunmi built-in printer, explicit UTF-8 selection | 128 |
| `ProfileGeneric58` | `ProfileGeneric80` | Common ESC/POS pages, starting point for other devices | 24 |

58 mm defaults to 384 dots and 32/42 columns in fonts A/B. 80 mm defaults to 576 dots and 48/64 columns except for the TM-T88 preset. Choose `ProfileEpsonTMT88` for a 512-dot head to avoid clipped logos and wrapped lines. `ProfileEpsonTM80` retains the TM-T20 geometry for compatibility. Check the paper width, column mode and code tables on a self-test print.

Epson Windows slots 45–51 target TM-T20II+ and TM-T88V+. On TM-T88IV+ use `ProfileEpsonTMT88.WithDOSPages()` for CP437, CP850, CP866, CP852 (slot 18) and CP858. For TM-T88II/III use `ProfileEpsonTMT88Legacy` with slots 0, 2, 16, 17 and 19. Never select slot 18 for CP852 on II/III. TM-T88III assigns it to Hebrew CP862. Verify the table and command support on older devices. On the Bixolon SRP-S300, slot 47 is CP1253 (Greek). The SRP-350plusIII mapping would select the wrong page there.

Xprinter presets use CP852 (18) for Hungarian double accents and CP858 (19) for the euro. For ZJiang ZJ-5870, verify that slot 19 exists and contains CP858. Some units stop at 18. Remove unsupported pages from a copied map. Only opt into Windows-1250 on a specific Xprinter or ZJiang unit that lists slot 72.

```go
profile := escpos.ProfileXprinter80.WithCodepageIndex(escpos.WPC1250, 72)
```

Treat presets and their maps as read-only. Profile methods copy the map, and a printer snapshots its profile at construction. For custom hardware, use `WithWidthMM(58)` or `WithWidthMM(80)` for paper size and `WithRasterChunkHeight(24)` for smaller strips. Set `WidthDots` to a multiple of eight, `ColumnsA` and `ColumnsB` to the measured widths, and `CodepageMap` to the supported subset. Every page needs a distinct index.

## European text and codepage matrix

Pass ordinary UTF-8 strings. The encoder keeps the active page while possible. When a switch is necessary, it finds the longest run within the current text call that a single supported page can encode. ASCII needs no switch. The Epson column covers the modern presets. The values below are decimal `ESC t` parameters. A dash means the preset omits that page.

| Codepage | Typical use | Epson | Star / Generic | Bixolon | Xprinter | Rongta | Sunmi single-byte |
| --- | --- | ---: | ---: | ---: | ---: | ---: | ---: |
| CP437 | US, box drawing | 0 | 0 | 0 | 0 | 0 | 0 |
| CP850 | Western Europe | 2 | 2 | 2 | 2 | 2 | 2 |
| CP852 | Hungarian, Polish, Czech, Slovak, Croatian | 18 | 18 | 18 | 18 | 18 | 18 |
| CP858 | Western Europe with euro | 19 | 19 | 19 | 19 | 19 | 19 |
| CP866 | Cyrillic | 17 | 17 | 17 | 17 | 7 | 17 |
| CP737 | Greek | 14 | — | 29 | — | 24 | 14 |
| CP857 | Turkish | 13 | — | 37 | — | 29 | 13 |
| WPC1250 | Central Europe with euro | 45 | — | 47 | — | 30 | — |
| WPC1251 | Cyrillic | 46 | — | 28 | — | 6 | — |
| WPC1252 | Western Europe with euro | 16 | 16 | 16 | 16 | 16 | 16 |
| WPC1253 | Greek | 47 | — | 24 | — | 17 | — |
| WPC1254 | Turkish | 48 | — | 25 | — | 32 | — |
| WPC1257 | Baltic | 51 | — | 26 | — | 25 | — |
| ISO8859_2 | Central Europe | 39 | — | — | — | 36 | — |

CP852 maps `Ő ő Ű ű` to `8A 8B EB FB` in hex. The euro is `D5` on CP858 and `80` on Windows-1250 and Windows-1252. Romanian comma-below `ș ț` are distinct from cedilla forms. The listed legacy pages lack those comma-below characters.

- Default `FallbackTransliterate` tries `ş ţ Ş Ţ` for `ș ț Ș Ț` when available (including CP852 and Windows-1250), then `s t S T`. Without a Greek page, transliteration handles Greek letters together (`Ελλάδα αΩ` becomes `Ellada aO`), and replacement mode uses `?` for each Greek letter. A missing euro becomes `EUR`, curly quotes become straight quotes and unknown characters become `?`.
- `escpos.WithFallback(escpos.FallbackError)` returns `escpos.ErrUnmappable` for missing glyphs. `FallbackReplace` uses `?` for every missing glyph.
- Use `profile.WithUTF8(true)` or `escpos.WithUTF8(true)` for a printer already accepting UTF-8. Sunmi presets send `FS & FS C FF` on initialization, or `FS .` for single-byte mode. Exact Romanian output requires a compatible font and UTF-8 receiver.
- Text converts CRLF and lone CR to LF and each tab to one space. Other control characters and Unicode bidirectional controls are rejected. Common decomposed accents such as `o\u030B` are composed before fallback and layout. The built-in table covers the receipt alphabets without implementing full Unicode normalization.
- Layout counts printed cells after fallback. In UTF-8 mode, common East Asian wide and fullwidth characters take two cells each (`宫保鸡丁` takes eight). Complex emoji and printer-specific fonts can differ.

## Layout and commands

```go
r := p.NewReceipt().Font(escpos.FontA).RuleChar('=')
r.Columns(
    escpos.Column{Text: "2", Width: 4, Align: escpos.AlignCenter},
    escpos.Column{Text: "Café crème"},
    escpos.Column{Text: "7,50 €", Width: 10, Align: escpos.AlignRight},
)
r.Underline(true).Line("Order 42").Underline(false)
r.Size(2, 1).Right("7,50 €").Size(1, 1)
```

`Text` leaves the line open unless the text ends in a line break. `Line` ends it. Alignment changes, titles, images, symbols and cuts automatically finish an open line first. Start rows on a fresh line. `Align` selects the alignment. `Left`, `Center` and `Right` print one line and leave left alignment active. `Title` temporarily sets double-size bold. `Bold`, `Underline`, `Invert`, `Size(1..8, 1..8)` and `Font` persist. `Rule` uses the active font and width multiplier.

`KeyValue` wraps the label at word boundaries, breaks long words when necessary and aligns the value on the final line. A value that fits the line stays intact, on its own line if necessary. Only wider values wrap. In `Columns`, positive widths include padding and zero widths split the remaining cells. Add space within your widths when you need gutters. Format prices in the application.

`Feed` takes 0–255 lines. `Cut` and `CutFull` feed to the cutter with zero additional motion units, then request partial (`GS V 66 0`) or full (`GS V 65 0`) cutting. Preview also accepts Function A cuts (0, 1, 48, 49). `OpenCashDrawer(0)` selects connector pin 2 and `OpenCashDrawer(1)` pin 5. Only pass trusted commands to `Raw`. Restore any layout settings you change there.

`Beep()` uses the profile’s `BuzzerMode`. Xprinter, Rongta and Generic select `BuzzerESCB` (`ESC B 1 1`). Star ESC/POS, Bixolon SRP-350plusIII, Epson and Sunmi default to `BuzzerNone`. Requesting a beep on these profiles fails the job with `ErrUnsupportedFeature`. Check with `errors.Is`.

## Images and codes

```go
r.ImageBytes(pngBytes, escpos.WithDither(escpos.DitherThreshold),
    escpos.WithThreshold(150), escpos.WithImageAlignment(escpos.AlignLeft))
r.Image(img, escpos.WithDither(escpos.DitherAtkinson),
    escpos.WithImageMode(escpos.ImageModeESCStar))
r.QR("https://example.org/42", escpos.WithQRSize(5), escpos.WithQRLevel(escpos.QRQ))
r.Barcode("{C001234", escpos.CODE128, escpos.WithBarcodeHeight(72),
    escpos.WithBarcodeWidth(2), escpos.WithHRI(escpos.HRIBelow))
```

PNG and JPEG input is limited to 16 MiB, 16,777,216 pixels and 65,535 dots per dimension. `Image` accepts a bounded Go `image.Image`. Images composite over white, downscale with area averaging, preserve aspect ratio and pad the last byte with white. Small originals retain their size. Centered Floyd–Steinberg is the default. Try threshold mode for logos or Atkinson for high contrast.

`GS v 0` strips preserve error diffusion across their boundaries. Smaller strips reduce the printer’s per-command memory requirement. `ImageModeESCStar` sends the exact image width in 24-dot bands. Each line feed advances `BandFeedUnits` via `ESC 3`, followed by `ESC 2` after the last band. Star uses 43 units (24 × 360 / 203 rounded to the nearest unit). TM-T88 and Bixolon use 48 at 180 dpi with 1/360-inch motion units. Other presets use 24 at one unit per dot. Set `profile.BandFeedUnits` on a copy if the configured pitch differs. This field replaces `VerticalUnitsPerDot`.

QR uses native Model 2. Choose `QRL`, `QRM`, `QRQ` or `QRH`. Defaults are four dots and level M. The builder preserves valid UTF-8 bytes, rejects bidi controls and allows only tab, LF and CR among control characters. It calculates the smallest [QR version](https://www.qrcode.com/en/about/version.html) for a single numeric, alphanumeric or byte segment. Including four quiet modules on each side, the required width is `(17 + 4 × version + 8) × module size`. A symbol wider than `WidthDots` fails with `ErrQRTooWide`. Device firmware may impose additional limits.

The Star TSP100 ESC/POS emulator ignores native Star QR and buzzer commands. Both Star presets use `QRNone` and `BuzzerNone`, so `QR()` and `Beep()` return `ErrUnsupportedFeature` through the job. Pass a pre-rendered QR to `Image` at its intended size with a quiet zone and threshold dithering. Only on a model with verified native support, set `profile.QRMode` on a copy to `QRStarESCGy` (`ESC GS y`, 1–8 dots) or `QREpsonGSK` (`GS ( k`, 1–16 dots) as appropriate. Preview understands both.

Linear symbols use length-prefixed `GS k`. Use `EAN13`, `EAN8` or `UPCA` with or without the final check digit. Supplied digits are validated. `ITF` requires pairs of digits. `CODE39` supports its uppercase alphabet. `CODE128` defaults to printable subset B. An explicit `{B` is optional. Use `{C` followed by an even number of decimal digits for packed pairs. The encoded payload must fit in 255 bytes. Width and length checks include any automatic subset switches. `WithBarcodeWidth` accepts 2–6 dots (default 2). The builder checks the symbol including quiet zones against `WidthDots` and returns `ErrBarcodeTooWide` without sending the job if it cannot fit. For example, a 30-character CODE128 subset B symbol needs 770 dots at width 2.

## Transports and reliability

- `New(w, profile)` borrows any `io.Writer`. The caller closes it. Use this for serial ports or print bridges. Borrowed writers have no timeout by default. Supply `WithWriteTimeout` to set one. Give the printer exclusive access. On deadline-capable writers each write replaces the previous write deadline and clears it to zero afterward.
- `OpenDevice("/dev/usb/lp0", profile)` opens an existing writable path. Configure serial settings separately for devices like `/dev/ttyUSB0`. Opening a FIFO can block until a reader connects. On macOS an active FIFO write may block past its deadline even when setting the deadline succeeds. Use a socket if timely cancellation is essential.
- `ConnectTCP` defaults to a five-second dial timeout. `ConnectTCPContext` uses its context during dialing only. TCP and device writes default to 15 seconds per job. Use `WithConnectTimeout` and `WithWriteTimeout` to change those limits. Zero disables the corresponding timeout.
- Use `r.PrintContext(ctx)` or `p.PrintContext(ctx, r)` with a receipt created by `p`. Both the context and `WithWriteTimeout` include time waiting for earlier jobs. The timeout also applies to `Print()`. The earlier deadline wins. Deadline-aware writers get a write deadline that is cleared afterward. For ordinary writers and devices without deadline support, cancellation can return before the write finishes. The printer keeps the queue reserved until that write returns.
- Use one receipt per goroutine. Call `defer p.Close()` after opening a socket or device. `Close` closes the owned handle without waiting for the write queue. The OS or driver determines whether this interrupts a device write.
- Success means the writer accepted the bytes. A timeout, cancellation or disconnect can leave a partly delivered job. Check the device or spooler before retrying. After a TCP failure, close the old printer and reconnect with `ConnectTCP` or `ConnectTCPContext`. Build subsequent receipts on the new printer.

## References and development

The implementation follows [Epson’s command reference](https://download4.epson.biz/sec_pubs/pos/reference_en/escpos/commands.html), [Star’s ESC/POS emulator specification](https://www.starmicronics.com/support/Mannualfolder/com-emu_escpos_cm_en.pdf#page=15), the [Bixolon SRP-350plusIII command manual](https://sklep.elmatech.pl/templates/images/files/8272/1651763977-manual-srp-350352plusiii-command-english-rev-1-01-52343.pdf#page=47), and [Sunmi’s developer documentation](https://cdn.sunmi.com/public/generalfile/mgt-document/841c6680d673447ba9c5d9b1e1131d01.pdf#page=30). Vendor slot assignments also use [escpos-printer-db](https://github.com/receipt-print-hq/escpos-printer-db). Character tables derive from [Unicode mappings](https://www.unicode.org/Public/MAPPINGS/), with attribution in [NOTICE](NOTICE).

Run the same checks as CI. The dependency filter should print nothing.

```sh
gofmt -l .
go vet ./...
go test -race -count=1 -cover ./...
go mod tidy -diff
go list -deps -test -f '{{if not .Standard}}{{if not .Module}}{{.ImportPath}}{{else if not .Module.Main}}{{.ImportPath}}{{end}}{{end}}' ./...
```

See [SECURITY.md](SECURITY.md), [CHANGELOG.md](CHANGELOG.md) and the [MIT license](LICENSE).

For coding assistants, see [llms.txt](llms.txt) or install the [Agent Skill](skills/go-escpos/SKILL.md) with `npx skills add Appforge-Solution/go-escpos`.

Maintained by [AppForge Solution Kft.](https://appforge.hu) — custom enterprise ERP, retail POS, and production AI engineering in Budapest & the EU.
