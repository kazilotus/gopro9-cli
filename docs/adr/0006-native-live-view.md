# ADR 0006: Native live view through the platform decoder, cgo on macOS only

**Status:** accepted · 2026-12-16

## Context

`stream play` hands the UDP MPEG-TS to ffplay, mpv or vlc. Each of those adds a
demuxer probe, a decoder frame-threading delay and a presentation queue on top of the
camera's encoder latency, and each has its own flags to fight. The owner asked for the
shortest possible path with no third-party software.

Measured on the HERO9 webcam stream: H.264 High 1920x1080 at 29.97 fps, no B-frames
(PTS == DTS), IDR every 10 frames, AUD + SPS + PPS in band at every GOP, 7 TS packets per
datagram, AAC and two unused PIDs alongside. Because there are no B-frames, decode order
is display order and nothing has to be held back.

## Decision

- `pkg/gopro/mpegts`: a narrow TS demuxer (PAT/PMT in one packet, first H.264 PID,
  PES reassembly, continuity-counter tracking). Glitches are counted, never fatal.
- `pkg/gopro/h264`: Annex B splitting, parameter-set and IDR detection, AVCC re-framing.
  No decoding in Go.
- `internal/viewer`: on macOS, an `AVSampleBufferDisplayLayer` fed with
  `CMSampleBuffer`s carrying `kCMSampleAttachmentKey_DisplayImmediately`. The layer
  owns the VideoToolbox session; each picture is displayed as soon as it is decoded.
  Rotation is a layer transform (free). Implemented in Objective-C behind a four-function
  C header, built with cgo. Other platforms compile a stub that returns
  `ErrUnsupported`; `stream play` remains available everywhere.
- `internal/liveview`: the feeder joining the three, with parameter-set-first and
  resume-at-keyframe rules. It is tested against a real recording replayed by the fake
  camera and by the hardware e2e suite with a counting screen, so the Cocoa window is the
  only untested line and it is five calls long.
- Releases: darwin binaries are built with `CGO_ENABLED=1` on a macOS runner (Apple
  clang cross-compiles amd64); Linux and Windows stay `CGO_ENABLED=0`.

## Consequences

- The main goroutine is pinned to the main thread at process start
  (`runtime.LockOSThread` in `cmd/gopro9`), which Cocoa requires and nothing else minds.
- Windows and Linux users keep an external-player path; a native viewer there would need
  Media Foundation or VA-API bindings and is out of scope.
- Audio is deliberately not played: the viewer is for framing and monitoring.
