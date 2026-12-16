package mpegts_test

import (
	"math/rand/v2"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kazilotus/gopro9-cli/pkg/gopro/mpegts"
)

// fixture is 1 s of 64x64 H.264 (High, no B-frames, GOP 10, AUD + in-band
// SPS/PPS) plus AAC, muxed the way the HERO9 does it.
func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "streams", "testsrc_64x64_1s.ts"))
	require.NoError(t, err)
	require.Equal(t, 0, len(b)%mpegts.PacketSize, "fixture must be packet aligned")
	return b
}

func demuxAll(t *testing.T, chunks [][]byte) ([]mpegts.AccessUnit, *mpegts.Demuxer) {
	t.Helper()
	var aus []mpegts.AccessUnit
	d := mpegts.NewDemuxer(func(au mpegts.AccessUnit) { aus = append(aus, au) })
	for _, c := range chunks {
		n, err := d.Write(c)
		require.NoError(t, err)
		require.Len(t, c, n)
	}
	d.Flush()
	return aus, d
}

func TestDemuxFixture(t *testing.T) {
	t.Parallel()
	aus, d := demuxAll(t, [][]byte{fixture(t)})
	require.Len(t, aus, 30, "30 frames at 30 fps")
	assert.NotEqual(t, -1, d.VideoPID())
	st := d.Stats()
	assert.Equal(t, int64(30), st.AccessUnits)
	assert.Zero(t, st.Discontinuities)
	assert.Zero(t, st.Dropped)
	assert.Zero(t, st.SyncLosses)
	assert.Positive(t, st.Packets)

	// Timestamps advance by one frame of 90 kHz ticks (3003 at 29.97, 3000 at 30).
	for i := 1; i < len(aus); i++ {
		assert.Equal(t, int64(3000), aus[i].PTS-aus[i-1].PTS, "frame %d", i)
		assert.Equal(t, aus[i].PTS, aus[i].DTS, "no B-frames so DTS == PTS")
	}
	// Every unit starts with an Annex B start code and an access unit delimiter.
	for i, au := range aus {
		require.GreaterOrEqual(t, len(au.Data), 6, "frame %d", i)
		assert.Equal(t, []byte{0, 0, 0, 1, 0x09}, au.Data[:5], "frame %d should start with AUD", i)
	}
}

func TestDemuxChunkBoundariesDoNotMatter(t *testing.T) {
	t.Parallel()
	whole := fixture(t)
	want, _ := demuxAll(t, [][]byte{whole})

	rng := rand.New(rand.NewPCG(1, 2))
	var chunks [][]byte
	for i := 0; i < len(whole); {
		n := 1 + rng.IntN(1500)
		if i+n > len(whole) {
			n = len(whole) - i
		}
		chunks = append(chunks, whole[i:i+n])
		i += n
	}
	got, _ := demuxAll(t, chunks)
	require.Len(t, got, len(want))
	for i := range want {
		assert.Equal(t, want[i].PTS, got[i].PTS)
		assert.Equal(t, want[i].Data, got[i].Data, "frame %d", i)
	}
}

func TestDemuxResyncsAfterGarbage(t *testing.T) {
	t.Parallel()
	whole := fixture(t)
	junk := append([]byte("not a transport stream at all, just noise"), whole...)
	aus, d := demuxAll(t, [][]byte{junk})
	assert.Len(t, aus, 30)
	assert.Positive(t, d.Stats().SyncLosses)
}

func TestDemuxDiscontinuityDropsPartialUnit(t *testing.T) {
	t.Parallel()
	whole := fixture(t)
	// Find the video PID, then remove one mid-PES video packet so the
	// continuity counter skips.
	probe := mpegts.NewDemuxer(nil)
	_, _ = probe.Write(whole)
	vpid := probe.VideoPID()
	require.NotEqual(t, -1, vpid)

	var cut []byte
	removed := false
	for i := 0; i+mpegts.PacketSize <= len(whole); i += mpegts.PacketSize {
		pkt := whole[i : i+mpegts.PacketSize]
		pid := int(pkt[1]&0x1f)<<8 | int(pkt[2])
		pusi := pkt[1]&0x40 != 0
		if !removed && pid == vpid && !pusi && i > 20*mpegts.PacketSize {
			removed = true
			continue
		}
		cut = append(cut, pkt...)
	}
	require.True(t, removed)
	aus, d := demuxAll(t, [][]byte{cut})
	assert.Len(t, aus, 29, "exactly the damaged picture is discarded")
	assert.Equal(t, int64(1), d.Stats().Discontinuities)
	assert.Equal(t, int64(1), d.Stats().Dropped)
}

func TestDemuxIgnoresSyntheticPacketsWithoutPayload(t *testing.T) {
	t.Parallel()
	// What the fake camera emits: sync bytes with zeroed headers.
	pkt := make([]byte, mpegts.PacketSize*7)
	for i := 0; i < 7; i++ {
		pkt[i*mpegts.PacketSize] = 0x47
	}
	aus, d := demuxAll(t, [][]byte{pkt, pkt})
	assert.Empty(t, aus)
	assert.Equal(t, int64(14), d.Stats().Packets)
	assert.Equal(t, -1, d.VideoPID())
}

func TestDemuxEmptyAndShortWrites(t *testing.T) {
	t.Parallel()
	aus, d := demuxAll(t, [][]byte{nil, {}, {0x47}, {0x00, 0x00}})
	assert.Empty(t, aus)
	assert.Zero(t, d.Stats().Packets)
}

func FuzzDemuxer(f *testing.F) {
	seed, err := os.ReadFile(filepath.Join("..", "..", "..", "testdata", "streams", "testsrc_64x64_1s.ts"))
	if err == nil {
		f.Add(seed[:mpegts.PacketSize*20])
	}
	f.Add([]byte{0x47, 0x40, 0x00, 0x10, 0x00})
	f.Fuzz(func(_ *testing.T, data []byte) {
		d := mpegts.NewDemuxer(func(mpegts.AccessUnit) {})
		_, _ = d.Write(data)
		_, _ = d.Write(data[len(data)/2:])
		d.Flush()
	})
}
