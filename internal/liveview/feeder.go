// Package liveview joins the pieces of the native live view: transport
// stream in, parsed H.264 access units out to a viewer.Screen, with the
// bookkeeping a decoder needs (parameter sets first, resume at keyframes).
package liveview

import (
	"bytes"
	"errors"
	"sync"

	"github.com/kazilotus/gopro9-cli/internal/viewer"
	"github.com/kazilotus/gopro9-cli/pkg/gopro/h264"
	"github.com/kazilotus/gopro9-cli/pkg/gopro/mpegts"
)

// Stats describe what the feeder has done so far.
type Stats struct {
	Frames    int64 `json:"frames" yaml:"frames"`
	Keyframes int64 `json:"keyframes" yaml:"keyframes"`
	// Skipped counts pictures not shown: before the first parameter sets,
	// while waiting for a keyframe, or discarded by the demuxer.
	Skipped int64        `json:"skipped" yaml:"skipped"`
	Demux   mpegts.Stats `json:"demux" yaml:"demux"`
}

// Feeder is an io.Writer for raw transport stream bytes that drives a Screen.
type Feeder struct {
	screen viewer.Screen
	demux  *mpegts.Demuxer

	mu        sync.Mutex
	carried   mpegts.Stats // demuxer counters from sessions before a Reset
	sps, pps  []byte
	formatSet bool
	needKey   bool
	frames    int64
	keyframes int64
	skipped   int64
	err       error
}

// New returns a feeder that displays on screen.
func New(screen viewer.Screen) *Feeder {
	f := &Feeder{screen: screen, needKey: true}
	f.demux = mpegts.NewDemuxer(f.onAccessUnit)
	return f
}

// Write consumes transport stream bytes (any chunking). It returns the first
// fatal screen error so stream.Receive stops.
func (f *Feeder) Write(p []byte) (int, error) {
	f.mu.Lock()
	err := f.err
	demux := f.demux
	f.mu.Unlock()
	if err != nil {
		return 0, err
	}
	return demux.Write(p)
}

// Reset prepares for a new stream session after a reconnect: demuxer state
// is discarded and display resumes at the next keyframe. Parameter sets are
// kept so an unchanged format does not reinstall. Counters carry on.
func (f *Feeder) Reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	stats := f.demux.Stats()
	f.demux = mpegts.NewDemuxer(f.onAccessUnit)
	f.carried.Packets += stats.Packets
	f.carried.SyncLosses += stats.SyncLosses
	f.carried.Discontinuities += stats.Discontinuities
	f.carried.Dropped += stats.Dropped
	f.carried.AccessUnits += stats.AccessUnits
	f.needKey = true
}

// Flush emits a picture still being assembled. A live stream completes each
// picture when the next one starts, so this only matters at end of stream.
func (f *Feeder) Flush() {
	f.mu.Lock()
	demux := f.demux
	f.mu.Unlock()
	demux.Flush()
}

// Err returns the first fatal error, if any.
func (f *Feeder) Err() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.err
}

// Stats returns a snapshot.
func (f *Feeder) Stats() Stats {
	f.mu.Lock()
	defer f.mu.Unlock()
	d := f.demux.Stats()
	d.Packets += f.carried.Packets
	d.SyncLosses += f.carried.SyncLosses
	d.Discontinuities += f.carried.Discontinuities
	d.Dropped += f.carried.Dropped
	d.AccessUnits += f.carried.AccessUnits
	return Stats{Frames: f.frames, Keyframes: f.keyframes, Skipped: f.skipped + d.Dropped, Demux: d}
}

func (f *Feeder) onAccessUnit(au mpegts.AccessUnit) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return
	}
	pic := h264.Parse(au.Data)
	if pic.SPS != nil && pic.PPS != nil && (!bytes.Equal(pic.SPS, f.sps) || !bytes.Equal(pic.PPS, f.pps)) {
		if err := f.screen.SetParameterSets(pic.SPS, pic.PPS); err != nil {
			f.err = err
			return
		}
		f.sps = append([]byte(nil), pic.SPS...)
		f.pps = append([]byte(nil), pic.PPS...)
		f.formatSet = true
		f.needKey = true
	}
	if !f.formatSet || (f.needKey && !pic.Key) {
		f.skipped++
		return
	}
	sample := h264.AVCC(pic.NALUs, h264.IsParameterOrDelimiter)
	if len(sample) == 0 {
		f.skipped++
		return
	}
	err := f.screen.Enqueue(sample)
	switch {
	case err == nil:
		f.needKey = false
	case errors.Is(err, viewer.ErrNeedKeyframe):
		f.needKey = true
		f.skipped++
		return
	default:
		f.err = err
		return
	}
	f.frames++
	if pic.Key {
		f.keyframes++
	}
}
