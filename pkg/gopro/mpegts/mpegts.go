// Package mpegts is a small MPEG-2 transport stream demuxer tuned for the
// HERO9's live output (preview stream and webcam mode). It locates the first
// H.264 elementary stream through PAT/PMT and reassembles its PES packets
// into access units. Scope is deliberately narrow: one program, PAT and PMT
// that fit in a single packet, no scrambling, no CRC verification. Anything
// outside that scope is counted in Stats rather than treated as an error so a
// live view keeps running through glitches.
package mpegts

import "bytes"

// PacketSize is the fixed MPEG-TS packet size.
const PacketSize = 188

const (
	syncByte      = 0x47
	nullPID       = 0x1fff
	tableIDPAT    = 0x00
	tableIDPMT    = 0x02
	streamTypeAVC = 0x1b
	maxPESBytes   = 4 << 20 // a 1080p I-frame is well under 1 MiB; cap runaway PES
)

// StreamTypeH264 is the PMT stream_type for ITU-T H.264 / ISO 14496-10 video.
const StreamTypeH264 = streamTypeAVC

// NoTimestamp marks a missing PTS or DTS.
const NoTimestamp = int64(-1)

// AccessUnit is one video PES payload: the Annex B byte stream of a single
// coded picture (the HERO9 emits exactly one picture per PES packet).
type AccessUnit struct {
	// PTS and DTS are 90 kHz timestamps, or NoTimestamp when absent.
	PTS int64
	DTS int64
	// Data is the Annex B elementary stream for this picture. It is owned by
	// the receiver; the demuxer never reuses it.
	Data []byte
}

// Stats count what the demuxer has seen since creation.
type Stats struct {
	Packets         int64 `json:"packets" yaml:"packets"`
	SyncLosses      int64 `json:"sync_losses" yaml:"sync_losses"`
	Discontinuities int64 `json:"discontinuities" yaml:"discontinuities"`
	Dropped         int64 `json:"dropped" yaml:"dropped"` // access units discarded as incomplete
	AccessUnits     int64 `json:"access_units" yaml:"access_units"`
}

// Demuxer consumes transport stream bytes and emits video access units.
// It implements io.Writer so it can sit behind stream.Receive.
type Demuxer struct {
	onVideo func(AccessUnit)

	pmtPID   int
	videoPID int

	partial []byte // tail of the previous Write shorter than one packet
	pes     []byte // PES payload of the access unit being assembled
	cur     AccessUnit
	pesOpen bool
	lastCC  int

	stats Stats
}

// NewDemuxer returns a demuxer that calls onVideo for each complete access unit.
func NewDemuxer(onVideo func(AccessUnit)) *Demuxer {
	return &Demuxer{onVideo: onVideo, pmtPID: -1, videoPID: -1, lastCC: -1}
}

// Stats returns a snapshot of the counters.
func (d *Demuxer) Stats() Stats { return d.stats }

// VideoPID returns the elementary PID carrying H.264, or -1 until the PMT is seen.
func (d *Demuxer) VideoPID() int { return d.videoPID }

// Write feeds transport stream bytes. Datagram boundaries do not matter:
// partial packets are carried over to the next call. It never fails.
func (d *Demuxer) Write(p []byte) (int, error) {
	buf := p
	if len(d.partial) > 0 {
		joined := make([]byte, 0, len(d.partial)+len(p))
		joined = append(joined, d.partial...)
		joined = append(joined, p...)
		buf = joined
		d.partial = nil
	}
	i := 0
	for len(buf)-i >= PacketSize {
		if buf[i] != syncByte {
			d.stats.SyncLosses++
			j := bytes.IndexByte(buf[i+1:], syncByte)
			if j < 0 {
				return len(p), nil
			}
			i += 1 + j
			continue
		}
		d.packet(buf[i : i+PacketSize])
		i += PacketSize
	}
	if i < len(buf) {
		d.partial = append([]byte(nil), buf[i:]...)
	}
	return len(p), nil
}

// Flush emits the access unit being assembled, if any. Call it when the
// stream ends; a live stream never needs it because each new PES start
// completes the previous unit.
func (d *Demuxer) Flush() { d.emit() }

func (d *Demuxer) packet(pkt []byte) {
	d.stats.Packets++
	tei := pkt[1]&0x80 != 0
	pusi := pkt[1]&0x40 != 0
	pid := int(pkt[1]&0x1f)<<8 | int(pkt[2])
	afc := (pkt[3] >> 4) & 3
	cc := int(pkt[3] & 0x0f)
	if pid == nullPID || afc&1 == 0 {
		return // null packet or adaptation field only
	}
	off := 4
	if afc&2 != 0 {
		off += 1 + int(pkt[4])
	}
	if off > len(pkt) {
		return
	}
	payload := pkt[off:]
	switch pid {
	case 0:
		if pusi {
			d.parsePAT(section(payload))
		}
	case d.pmtPID:
		if pusi {
			d.parsePMT(section(payload))
		}
	case d.videoPID:
		if tei {
			d.abort()
			return
		}
		d.video(payload, pusi, cc)
	}
}

// section strips the pointer field and returns the PSI section bytes present
// in this packet, truncated to section_length when that is shorter.
func section(payload []byte) []byte {
	if len(payload) < 1 {
		return nil
	}
	ptr := int(payload[0])
	if 1+ptr >= len(payload) {
		return nil
	}
	s := payload[1+ptr:]
	if len(s) < 3 {
		return nil
	}
	length := 3 + (int(s[1]&0x0f)<<8 | int(s[2]))
	if length < len(s) {
		s = s[:length]
	}
	return s
}

func (d *Demuxer) parsePAT(s []byte) {
	if len(s) < 12 || s[0] != tableIDPAT {
		return
	}
	for i := 8; i+4 <= len(s)-4; i += 4 {
		program := int(s[i])<<8 | int(s[i+1])
		pid := int(s[i+2]&0x1f)<<8 | int(s[i+3])
		if program != 0 {
			d.pmtPID = pid
			return
		}
	}
}

func (d *Demuxer) parsePMT(s []byte) {
	if len(s) < 16 || s[0] != tableIDPMT {
		return
	}
	infoLen := int(s[10]&0x0f)<<8 | int(s[11])
	for i := 12 + infoLen; i+5 <= len(s)-4; {
		streamType := s[i]
		pid := int(s[i+1]&0x1f)<<8 | int(s[i+2])
		esLen := int(s[i+3]&0x0f)<<8 | int(s[i+4])
		if streamType == streamTypeAVC {
			if pid != d.videoPID {
				d.abort()
				d.videoPID = pid
				d.lastCC = -1
			}
			return
		}
		i += 5 + esLen
	}
}

func (d *Demuxer) video(payload []byte, pusi bool, cc int) {
	if d.lastCC >= 0 {
		switch {
		case cc == d.lastCC && !pusi:
			return // legal duplicate packet
		case cc != (d.lastCC+1)&0x0f:
			d.stats.Discontinuities++
			d.abort()
		}
	}
	d.lastCC = cc
	if pusi {
		d.emit()
		d.startPES(payload)
		return
	}
	if !d.pesOpen {
		return
	}
	if len(d.pes)+len(payload) > maxPESBytes {
		d.abort()
		return
	}
	d.pes = append(d.pes, payload...)
}

func (d *Demuxer) startPES(p []byte) {
	// packet_start_code_prefix (3) stream_id (1) PES_packet_length (2)
	// '10' flags (1) PTS_DTS flags (1) PES_header_data_length (1)
	if len(p) < 9 || p[0] != 0 || p[1] != 0 || p[2] != 1 || p[6]&0xc0 != 0x80 {
		return
	}
	flags := p[7]
	hdrLen := int(p[8])
	start := 9 + hdrLen
	if start > len(p) {
		return
	}
	au := AccessUnit{PTS: NoTimestamp, DTS: NoTimestamp}
	if flags&0x80 != 0 && hdrLen >= 5 {
		au.PTS = timestamp(p[9:14])
		au.DTS = au.PTS
	}
	if flags&0xc0 == 0xc0 && hdrLen >= 10 {
		au.DTS = timestamp(p[14:19])
	}
	d.cur = au
	d.pes = append(d.pes[:0], p[start:]...)
	d.pesOpen = true
}

func timestamp(b []byte) int64 {
	return int64(b[0]>>1&0x07)<<30 |
		int64(b[1])<<22 |
		int64(b[2]>>1&0x7f)<<15 |
		int64(b[3])<<7 |
		int64(b[4]>>1&0x7f)
}

func (d *Demuxer) emit() {
	if !d.pesOpen {
		return
	}
	d.pesOpen = false
	if len(d.pes) == 0 {
		return
	}
	au := d.cur
	au.Data = append([]byte(nil), d.pes...)
	d.pes = d.pes[:0]
	d.stats.AccessUnits++
	if d.onVideo != nil {
		d.onVideo(au)
	}
}

func (d *Demuxer) abort() {
	if d.pesOpen {
		d.stats.Dropped++
	}
	d.pesOpen = false
	d.pes = d.pes[:0]
}
