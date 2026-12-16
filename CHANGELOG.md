# Changelog

All notable changes to this project are documented here. The format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and the project adheres to
[Semantic Versioning](https://semver.org).

## [Unreleased]

### Added

- `stream view`: a native low-latency live view on macOS with no third-party player. The
  camera's MPEG-TS is demuxed in Go (`pkg/gopro/mpegts`), the H.264 access units are
  re-framed for the hardware decoder (`pkg/gopro/h264`) and handed to
  `AVSampleBufferDisplayLayer`, which shows each picture the moment it is decoded. Supports
  the preview and the webcam stream (`--webcam --res --fov`) and `--rotate 90|180|270`,
  with `r` / `R` turning the picture live. When packets stop (cable pulled, camera
  restarted) the window stays open with "reconnecting" in its title and the same stream is
  restarted once the camera answers again (`--reconnect`, `--reconnect-timeout`,
  `--reconnect-wait`). Verified on
  hardware at 1080p30 with about 4 % CPU. Other platforms get a clear "unsupported" exit
  and keep `stream play`.
- `--fov` on `stream play` and `stream record` when `--webcam` is set.
- The fake camera can replay a real transport stream (`StreamFixture`) so the live-view
  pipeline is tested end to end without hardware.

### Changed

- macOS release binaries are built with cgo on a macOS runner (needed for the native
  viewer); Linux and Windows stay pure Go.

### Security

- Toolchain go1.26.12 and golang.org/x/net v0.64.0 to clear GO-2026-7052 (net/http trailer CPU
  exhaustion) reported by govulncheck.

### Fixed

- Auto-discovery keeps re-probing until its window closes (8 s when `--host` is not
  given) instead of giving up after one 1.5 s attempt. The HERO9 ignores HTTP for a few
  seconds after a webcam or preview stop and on first contact after idling, which used
  to surface as "no camera found" right after `stream view` or `webcam stop` returned.
  Interfaces without a camera stop retrying as soon as one answers, so the common case
  is as fast as before.
- mDNS enrichment re-queries once when the first query is silent, and also listens on
  the multicast group so RFC 6762 multicast replies are not missed.
- mDNS discovery now pins the multicast query to each interface (`IP_MULTICAST_IF`). Binding the
  socket to the interface address was not enough: the kernel routed `224.0.0.251` through the
  default route (Wi-Fi), so the camera on the USB link never saw the query and `doctor` reported
  a `mdns warn` with firmware and serial missing from `discover`.
- `webcam start --fov` now applies the lens with the only sequence HERO9 firmware honours
  (stop → set webcam-digital-lenses → start); the camera ignores the `fov` query parameter and
  resets the lens to Superview when entering webcam mode.

## [0.1.0] - 2026-10-23

First public release. Verified end to end against a HERO9 Black on firmware HD9.01.01.72.00
and GoPro Labs 72.70 over USB-C.

### Changed

- Module targets Go 1.26 (toolchain go1.26.10) to pick up the crypto/x509 fix flagged by govulncheck.

### Added

- `config show|path|set` with a `$XDG_CONFIG_HOME/gopro9/config.yaml` file (flags > env > file).
- Generated command reference under `docs/commands/`, architecture decision records, hardware e2e
  suite covering media, telemetry and state-preserving mutations.
- M5 labs + telemetry: `labs qr|time|build|validate|explain|extensions` (Labs command-language
  parser, validator, builder, QR rendering to terminal/PNG/SVG); GPMF decoder with MP4 gpmd
  track extraction; `media telemetry --format summary|gpx|csv|json|raw` and `--from FILE`.
- M4 live: `webcam start|preview|stop|exit|status|version`, `stream start|stop|play|record`
  (UDP MPEG-TS receiver with stats, player hand-off to ffplay/mpv/vlc).
- M3 media: `media list|tree|download|thumbnail|screennail|gpmf|telemetry|hilight|delete`;
  resumable, size-verified, parallel downloads with turbo transfer; LRV/THM companions.
- M2 control: `shutter start|stop|toggle`, `capture video|photo|timelapse`, `preset list|load|group`,
  `setting list|get|set|describe|dump|apply` with typed validation and HERO9 support warnings,
  `zoom`, `power sleep|locate`, `turbo on|off`.
- M1 connect: USB discovery (subnet probe + native mDNS), `discover`, `doctor` (link checks,
  Host-guard test, capability-drift probes, fixture recording), `info`, `status`, `state`
  (typed, `--raw`, `--watch`), `keepalive`, `datetime get|set|sync`, `capabilities`.
- SDK: `pkg/gopro` facade, `transport`, `ogp`, `gpcontrol`, `presets`, `discovery`; generated
  `settings`, `status` and `capability` packages from the vendored Open GoPro spec.
- Fake HERO9 (`internal/fakecam`) driving CLI golden tests; hardware e2e suite behind `-tags e2e`.
- M0 skeleton: `version`, `completion`, `docs` commands; output formats table/json/yaml/plain;
  sysexits-style exit codes; CI (lint, tests on 3 OSes, cross-build, govulncheck, GoReleaser snapshot).

[Unreleased]: https://github.com/kazilotus/gopro9-cli/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/kazilotus/gopro9-cli/releases/tag/v0.1.0
