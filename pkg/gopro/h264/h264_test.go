package h264_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kazilotus/gopro9-cli/pkg/gopro/h264"
	"github.com/kazilotus/gopro9-cli/pkg/gopro/mpegts"
)

func TestSplitHandlesBothStartCodes(t *testing.T) {
	t.Parallel()
	in := []byte{
		0, 0, 0, 1, 0x09, 0xf0, // AUD, 4-byte start code
		0, 0, 1, 0x67, 0x42, 0x00, 0x1e, // SPS, 3-byte start code
		0, 0, 0, 1, 0x68, 0xce, // PPS
		0, 0, 1, 0x65, 0x88, 0x84, 0x00, // IDR slice, trailing zero trimmed
	}
	n := h264.Split(in)
	require.Len(t, n, 4)
	assert.Equal(t, h264.NALAUD, h264.TypeOf(n[0]))
	assert.Equal(t, h264.NALSPS, h264.TypeOf(n[1]))
	assert.Equal(t, h264.NALPPS, h264.TypeOf(n[2]))
	assert.Equal(t, h264.NALIDR, h264.TypeOf(n[3]))
	assert.Equal(t, []byte{0x65, 0x88, 0x84}, n[3])
}

func TestSplitEdgeCases(t *testing.T) {
	t.Parallel()
	assert.Empty(t, h264.Split(nil))
	assert.Empty(t, h264.Split([]byte{0, 0, 1}), "start code with no payload")
	assert.Empty(t, h264.Split([]byte{1, 2, 3}), "no start code at all")
	assert.Equal(t, h264.NALType(0), h264.TypeOf(nil))
}

func TestNALTypeString(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "idr", h264.NALIDR.String())
	assert.Equal(t, "sps", h264.NALSPS.String())
	assert.Equal(t, "nal-14", h264.NALType(14).String())
	assert.Equal(t, "nal-0", h264.NALType(0).String())
}

func TestAVCCRoundTrip(t *testing.T) {
	t.Parallel()
	nalus := [][]byte{{0x09, 0xf0}, {0x67, 1, 2}, {0x68, 3}, {0x65, 4, 5, 6}}
	all := h264.AVCC(nalus, nil)
	back, err := h264.SplitAVCC(all)
	require.NoError(t, err)
	assert.Equal(t, nalus, back)

	slicesOnly := h264.AVCC(nalus, h264.IsParameterOrDelimiter)
	back, err = h264.SplitAVCC(slicesOnly)
	require.NoError(t, err)
	assert.Equal(t, [][]byte{{0x65, 4, 5, 6}}, back)
	assert.Equal(t, []byte{0, 0, 0, 4, 0x65, 4, 5, 6}, slicesOnly)
}

func TestSplitAVCCRejectsGarbage(t *testing.T) {
	t.Parallel()
	_, err := h264.SplitAVCC([]byte{0, 0})
	require.ErrorIs(t, err, h264.ErrBadAVCC)
	_, err = h264.SplitAVCC([]byte{0, 0, 0, 9, 1})
	require.ErrorIs(t, err, h264.ErrBadAVCC)
	out, err := h264.SplitAVCC(nil)
	require.NoError(t, err)
	assert.Empty(t, out)
}

func TestParseRealAccessUnits(t *testing.T) {
	t.Parallel()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "streams", "testsrc_64x64_1s.ts"))
	require.NoError(t, err)
	var aus []h264.AccessUnit
	d := mpegts.NewDemuxer(func(au mpegts.AccessUnit) { aus = append(aus, h264.Parse(au.Data)) })
	_, _ = d.Write(b)
	d.Flush()
	require.Len(t, aus, 30)

	keys := 0
	for i, au := range aus {
		isGOPStart := i%10 == 0
		assert.Equal(t, isGOPStart, au.Key, "frame %d keyframe", i)
		if isGOPStart {
			assert.NotNil(t, au.SPS, "frame %d carries SPS", i)
			assert.NotNil(t, au.PPS, "frame %d carries PPS", i)
			assert.Equal(t, h264.NALSPS, h264.TypeOf(au.SPS))
			assert.Equal(t, h264.NALPPS, h264.TypeOf(au.PPS))
			keys++
		} else {
			assert.Nil(t, au.SPS, "frame %d", i)
		}
		assert.Equal(t, h264.NALAUD, h264.TypeOf(au.NALUs[0]), "frame %d starts with AUD", i)
		avcc := h264.AVCC(au.NALUs, h264.IsParameterOrDelimiter)
		units, uerr := h264.SplitAVCC(avcc)
		require.NoError(t, uerr)
		for _, u := range units {
			assert.False(t, h264.IsParameterOrDelimiter(h264.TypeOf(u)))
		}
	}
	assert.Equal(t, 3, keys)
}
