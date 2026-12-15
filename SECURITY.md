# Security

Report vulnerabilities through [GitHub private vulnerability reporting](https://github.com/Appforge-Solution/go-escpos/security/advisories/new). If unavailable, contact [AppForge Solution Kft.](https://appforge.hu) privately. Include the Go version, library revision, printer profile, and a minimal synthetic reproduction. Omit real receipts, payment data, addresses and credentials. Fixes target the latest release.

## Real-time command protection

Printers can recognize real-time commands inside binary data. Before `Bytes()`, `Print()` or `PrintContext()` succeeds, the library scans the entire serialized job, including command headers, payload boundaries and `Raw`. The following three-byte prefixes (hex, inclusive ranges) fail with `ErrRealtimeCollision` before any bytes are returned or sent.

- `10 04 01–04` (DLE EOT)
- `10 05 00–02` (DLE ENQ)
- `10 14 01–08` (DLE DC4)

The image encoder changes one pixel bit per match in `GS v 0` or `ESC *` data, preserving the header. Numeric Code128 encodes pair 16 in subset B before 04, 05 or 20 to preserve the scanned digits. QR accepts valid UTF-8 and rejects control characters except tab, LF and CR. Both QR and text reject Unicode bidirectional controls.

Epson presets additionally send [`GS ( D`](https://download4.epson.biz/sec_pubs/pos/reference_en/escpos/gs_lparen_cd.html) (`1D 28 44 05 00 14 01 00 02 00`) after reset to disable real-time pulse and power-off where supported. The scan applies to every profile independently of firmware. `OpenCashDrawer` uses the separate `ESC p` command.

This guarantee covers these sequences in one unmodified job. Other device commands can still be dangerous. Never treat `Raw` as a safe input channel. Preview escapes literal markers and nonprinting characters, preserves structural line feeds and stops at 1 MiB or 10,000 lines with `[TRUNCATED]`.

## Trust boundaries

- Use a trusted device path or printer endpoint. Raw TCP provides neither authentication nor encryption. Restrict access to the printer network.
- Keep command selection, file paths and profile settings under application control. Never forward untrusted bytes to `Raw`. Restrict access to cutter and drawer operations.
- Text normalizes CRLF and CR to LF and tabs to spaces, then rejects all control characters except LF. Apply application-specific limits to line breaks and receipt length. Validate QR destinations independently.
- Encoded images have byte and pixel limits. Bound the total number of images, jobs and concurrent requests too. Supply trusted Go implementations of `image.Image` and `io.Writer`.
- Treat `Bytes`, `Preview`, transport errors, file errors and spool files as sensitive. The latter errors can include paths, network addresses or writer diagnostics.
- A failed write may have sent commands. Check the device or spooler before retrying a job.
