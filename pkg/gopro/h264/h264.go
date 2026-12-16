// Package h264 handles the little bit of H.264 syntax a live viewer needs:
// splitting an Annex B byte stream into NAL units, picking out parameter
// sets and keyframes, and re-framing units with length prefixes (AVCC) for
// hardware decoders such as VideoToolbox. It does not decode video.
package h264

import (
	"encoding/binary"
	"errors"
)

// NALType is the nal_unit_type field (low five bits of the NAL header).
type NALType uint8

// NAL unit types used by this package.
const (
	NALSlice    NALType = 1 // coded slice of a non-IDR picture
	NALIDR      NALType = 5 // coded slice of an IDR picture (keyframe)
	NALSEI      NALType = 6
	NALSPS      NALType = 7
	NALPPS      NALType = 8
	NALAUD      NALType = 9 // access unit delimiter
	NALEndSeq   NALType = 10
	NALFiller   NALType = 12
	NALSPSExt   NALType = 13
	NALAuxSlice NALType = 19
)

// String names the common types.
func (t NALType) String() string {
	switch t {
	case NALSlice:
		return "slice"
	case NALIDR:
		return "idr"
	case NALSEI:
		return "sei"
	case NALSPS:
		return "sps"
	case NALPPS:
		return "pps"
	case NALAUD:
		return "aud"
	case NALEndSeq:
		return "end-of-seq"
	case NALFiller:
		return "filler"
	case NALSPSExt:
		return "sps-ext"
	case NALAuxSlice:
		return "aux-slice"
	default:
		return "nal-" + itoa(int(t))
	}
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [3]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}

// TypeOf returns the type of a NAL unit (payload without start code).
func TypeOf(nalu []byte) NALType {
	if len(nalu) == 0 {
		return 0
	}
	return NALType(nalu[0] & 0x1f)
}

// Split cuts an Annex B byte stream into NAL units without their start
// codes. Both 3- and 4-byte start codes are accepted; trailing zero bytes
// (which legally belong to the next start code) are trimmed.
func Split(annexB []byte) [][]byte {
	var out [][]byte
	start := -1
	i := 0
	for i+3 <= len(annexB) {
		if annexB[i] == 0 && annexB[i+1] == 0 && annexB[i+2] == 1 {
			if start >= 0 {
				out = appendNALU(out, annexB[start:i])
			}
			i += 3
			start = i
			continue
		}
		i++
	}
	if start >= 0 {
		out = appendNALU(out, annexB[start:])
	}
	return out
}

func appendNALU(out [][]byte, n []byte) [][]byte {
	for len(n) > 0 && n[len(n)-1] == 0 {
		n = n[:len(n)-1]
	}
	if len(n) == 0 {
		return out
	}
	return append(out, n)
}

// AccessUnit is the parsed content of one coded picture.
type AccessUnit struct {
	// NALUs are the units in stream order, without start codes.
	NALUs [][]byte
	// SPS and PPS are the last parameter sets found in this unit, or nil.
	SPS, PPS []byte
	// Key is true when the picture contains an IDR slice.
	Key bool
}

// Parse splits an Annex B access unit and classifies it.
func Parse(annexB []byte) AccessUnit {
	au := AccessUnit{NALUs: Split(annexB)}
	for _, n := range au.NALUs {
		switch TypeOf(n) {
		case NALSPS:
			au.SPS = n
		case NALPPS:
			au.PPS = n
		case NALIDR:
			au.Key = true
		default:
		}
	}
	return au
}

// IsParameterOrDelimiter reports the unit types a decoder fed through a
// format description does not need inline: SPS, PPS and AUD.
func IsParameterOrDelimiter(t NALType) bool {
	return t == NALSPS || t == NALPPS || t == NALAUD
}

// AVCC re-frames NAL units with 4-byte big-endian length prefixes, skipping
// any unit for which skip returns true (skip may be nil).
func AVCC(nalus [][]byte, skip func(NALType) bool) []byte {
	size := 0
	for _, n := range nalus {
		if skip != nil && skip(TypeOf(n)) {
			continue
		}
		size += 4 + len(n)
	}
	out := make([]byte, 0, size)
	for _, n := range nalus {
		if skip != nil && skip(TypeOf(n)) {
			continue
		}
		out = binary.BigEndian.AppendUint32(out, uint32(len(n)))
		out = append(out, n...)
	}
	return out
}

// ErrBadAVCC is returned by SplitAVCC for a malformed length-prefixed stream.
var ErrBadAVCC = errors.New("h264: malformed length-prefixed stream")

// SplitAVCC is the inverse of AVCC.
func SplitAVCC(b []byte) ([][]byte, error) {
	var out [][]byte
	for len(b) > 0 {
		if len(b) < 4 {
			return nil, ErrBadAVCC
		}
		n := int(binary.BigEndian.Uint32(b))
		b = b[4:]
		if n > len(b) {
			return nil, ErrBadAVCC
		}
		out = append(out, b[:n])
		b = b[n:]
	}
	return out, nil
}
