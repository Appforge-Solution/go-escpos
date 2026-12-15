---
name: go-escpos
description: Build, test, or troubleshoot Go thermal receipts using github.com/Appforge-Solution/go-escpos. Use for ESC/POS character encoding, paper widths, logos, QR codes, barcodes, or printer transport integration.
---

# Go ESC/POS receipts

Read the [API examples and profile matrix](https://github.com/Appforge-Solution/go-escpos/blob/main/README.md) for the installed version. Import the package as `escpos`.

- Match the printer's active emulation and paper width. Start with `ProfileGeneric58` or `ProfileGeneric80` for unknown ESC/POS models. Copy a preset using a `With…` method before changing its map. Check the self-test before assigning a new page number.
- For 80 mm Epson printers choose `ProfileEpsonTMT20` (`ProfileEpsonTM80`, 576 dots, 48/64 columns) or `ProfileEpsonTMT88` (512 dots, 42/56 columns). Extended Windows slots 45–51 target TM-T20II+ and TM-T88V+. On TM-T88IV+ use `ProfileEpsonTMT88.WithDOSPages()` for DOS pages. Use `ProfileEpsonTMT88Legacy` on II/III to avoid slot 18 (Hebrew CP862 on III).
- Use `ProfileRongta58` or `ProfileRongta80` for RP326/RP332 tables. CP866 is at 7 and CP1253 at 17. `ProfileXprinter58` and `ProfileXprinter80` use CP852 and CP858 for Hungarian with euros. Only use `escpos.ProfileXprinter80.WithCodepageIndex(escpos.WPC1250, 72)` when the firmware lists slot 72. Bixolon SRP-S300 uses slot 47 for CP1253.
- Use `escpos.New(nil, profile).NewReceipt()` and `Bytes()` for development. Check errors and compare `escpos.PreviewWithProfile(raw, profile)` with a synthetic expected receipt. Check command bytes separately for styles and binary graphics.
- Pass UTF-8 Go strings directly. Use `WithFallback(escpos.FallbackError)` when substitutions are unacceptable. Common decomposed accents are composed before encoding. Romanian comma-below letters prefer cedilla equivalents in transliteration mode. Enable UTF-8 only for a compatible receiver such as Sunmi. Layout counts common wide CJK glyphs as two cells.
- Star TSP100 ESC/POS emulation ignores native QR and buzzer commands. Star profiles reject `QR()` and `Beep()` with `ErrUnsupportedFeature`. Print a raster QR with `Image` or override `QRMode` on a copy only for a model with verified native support. Epson, Bixolon and Sunmi also reject `Beep()`. Check `ErrQRTooWide` and `ErrBarcodeTooWide`. For 24-dot column bands `BandFeedUnits` defaults to 43 on Star, 48 on TM-T88 and Bixolon, and 24 elsewhere.
- Text and QR reject bidi controls. QR permits only tab, LF and CR among control characters. The complete job is checked for real-time command collisions, including `Raw`. Handle `ErrRealtimeCollision` before retrying.
- Format monetary values in the application. Use `KeyValue` and `Columns` for layout. Use `Line` to finish a text line before a graphic or symbol.
- Keep receipt input out of `Raw`. Do not send jobs, cut paper, or open a drawer during tests without explicit authorization. A write failure can mean partial delivery. Avoid automatic retries.
- Use a new receipt per job. Use `r.PrintContext(ctx)` or `p.PrintContext(ctx, r)` for cancellation. Both context deadlines and `WithWriteTimeout` include queue time. Writers without deadlines may finish after cancellation. Reconnect after TCP errors and check delivery before retrying. Close printers opened with `ConnectTCP` or `OpenDevice`. The caller owns writers passed to `New`.

Maintained by [AppForge Solution Kft.](https://appforge.hu).
