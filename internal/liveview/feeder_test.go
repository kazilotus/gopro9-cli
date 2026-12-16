package liveview_test

import (
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kazilotus/gopro9-cli/internal/liveview"
	"github.com/kazilotus/gopro9-cli/internal/viewer"
	"github.com/kazilotus/gopro9-cli/pkg/gopro/h264"
)

// fakeScreen records everything a real viewer would receive.
type fakeScreen struct {
	mu        sync.Mutex
	formats   int
	frames    [][]byte
	failNext  int // return ErrNeedKeyframe for the next N enqueues
	formatErr error
	enqErr    error
	closed    bool
}

func (s *fakeScreen) SetParameterSets(sps, pps []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.formatErr != nil {
		return s.formatErr
	}
	if h264.TypeOf(sps) != h264.NALSPS || h264.TypeOf(pps) != h264.NALPPS {
		return errors.New("wrong NAL types")
	}
	s.formats++
	return nil
}

func (s *fakeScreen) Enqueue(avcc []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.enqErr != nil {
		return s.enqErr
	}
	if s.failNext > 0 {
		s.failNext--
		return viewer.ErrNeedKeyframe
	}
	s.frames = append(s.frames, avcc)
	return nil
}

func (s *fakeScreen) Run() error { return nil }
func (s *fakeScreen) Close() {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
}
func (s *fakeScreen) Size() (int, int) { return 64, 64 }
func (s *fakeScreen) Rotate(int) error { return nil }
func (s *fakeScreen) Rotation() int    { return 0 }

func (s *fakeScreen) SetTitle(string) {}

func fixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "streams", "testsrc_64x64_1s.ts"))
	require.NoError(t, err)
	return b
}

func TestFeederShowsEveryFrameOnce(t *testing.T) {
	t.Parallel()
	scr := &fakeScreen{}
	f := liveview.New(scr)
	b := fixture(t)
	// Feed in camera-sized datagrams.
	for i := 0; i < len(b); i += 188 * 7 {
		end := min(i+188*7, len(b))
		n, err := f.Write(b[i:end])
		require.NoError(t, err)
		assert.Equal(t, end-i, n)
	}
	f.Flush()
	st := f.Stats()
	assert.Equal(t, int64(30), st.Frames)
	assert.Equal(t, int64(3), st.Keyframes)
	assert.Zero(t, st.Skipped)
	assert.Equal(t, 1, scr.formats, "identical SPS/PPS each GOP must not re-create the format")
	require.Len(t, scr.frames, 30)
	for i, fr := range scr.frames {
		units, err := h264.SplitAVCC(fr)
		require.NoError(t, err, "frame %d", i)
		for _, u := range units {
			assert.False(t, h264.IsParameterOrDelimiter(h264.TypeOf(u)), "frame %d carries %s inline", i, h264.TypeOf(u))
		}
	}
	require.NoError(t, f.Err())
}

func TestFeederResumesAtKeyframeAfterDecoderReset(t *testing.T) {
	t.Parallel()
	scr := &fakeScreen{failNext: 1}
	f := liveview.New(scr)
	_, err := f.Write(fixture(t))
	require.NoError(t, err)
	f.Flush()
	st := f.Stats()
	// Frame 0 (IDR) fails → skipped; frames 1..9 wait for the next IDR → skipped; 20 shown.
	assert.Equal(t, int64(20), st.Frames)
	assert.Equal(t, int64(10), st.Skipped)
	assert.Equal(t, int64(2), st.Keyframes)
}

func TestFeederStopsOnFatalScreenError(t *testing.T) {
	t.Parallel()
	boom := errors.New("display gone")
	scr := &fakeScreen{enqErr: boom}
	f := liveview.New(scr)
	b := fixture(t)
	_, _ = f.Write(b[:len(b)/2])
	require.ErrorIs(t, f.Err(), boom)
	_, err := f.Write(b[len(b)/2:])
	require.ErrorIs(t, err, boom, "later writes report the stored error so Receive stops")
	assert.Zero(t, f.Stats().Frames)
}

func TestFeederPropagatesFormatError(t *testing.T) {
	t.Parallel()
	bad := errors.New("bad sps")
	scr := &fakeScreen{formatErr: bad}
	f := liveview.New(scr)
	_, _ = f.Write(fixture(t))
	require.ErrorIs(t, f.Err(), bad)
	assert.Empty(t, scr.frames)
}

func TestFeederIgnoresPayloadFreePackets(t *testing.T) {
	t.Parallel()
	scr := &fakeScreen{}
	f := liveview.New(scr)
	pkt := make([]byte, 188*7)
	for i := 0; i < 7; i++ {
		pkt[i*188] = 0x47
	}
	_, err := f.Write(pkt)
	require.NoError(t, err)
	assert.Zero(t, f.Stats().Frames)
	assert.Equal(t, int64(7), f.Stats().Demux.Packets)
}

func TestFeederResetResumesAtKeyframeAndKeepsCounters(t *testing.T) {
	t.Parallel()
	scr := &fakeScreen{}
	f := liveview.New(scr)
	b := fixture(t)
	_, _ = f.Write(b)
	f.Flush()
	require.Equal(t, int64(30), f.Stats().Frames)

	f.Reset()
	// Replay from the middle of a GOP: frames before the next IDR are skipped,
	// the format is unchanged so it is not reinstalled, counters accumulate.
	_, _ = f.Write(b[len(b)/3:])
	f.Flush()
	st := f.Stats()
	assert.Greater(t, st.Frames, int64(30))
	assert.Positive(t, st.Skipped)
	assert.Equal(t, 1, scr.formats)
	assert.Equal(t, int64(30)+int64(len(scr.frames)-30), st.Frames)
	assert.Greater(t, st.Demux.Packets, int64(len(b)/188), "packets from both sessions are counted")
}
