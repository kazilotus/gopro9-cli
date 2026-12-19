package cli

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/kazilotus/gopro9-cli/internal/fakecam"
	"github.com/kazilotus/gopro9-cli/internal/viewer"
)

// testScreen stands in for the Cocoa window: Run blocks until Close or until
// `want` pictures have been shown.
type testScreen struct {
	mu      sync.Mutex
	want    int
	frames  int
	formats int
	opts    viewer.Options
	titles  []string
	done    chan struct{}
	once    sync.Once
}

func newTestScreen(want int) *testScreen {
	return &testScreen{want: want, done: make(chan struct{})}
}

func (s *testScreen) SetParameterSets(_, _ []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.formats++
	return nil
}

func (s *testScreen) Enqueue(_ []byte) error {
	s.mu.Lock()
	s.frames++
	n := s.frames
	s.mu.Unlock()
	if s.want > 0 && n >= s.want {
		s.Close()
	}
	return nil
}

func (s *testScreen) Run() error {
	<-s.done
	return nil
}

func (s *testScreen) Close()           { s.once.Do(func() { close(s.done) }) }
func (s *testScreen) Size() (int, int) { return 64, 64 }

func (s *testScreen) Rotate(int) error { return nil }
func (s *testScreen) Rotation() int    { return s.opts.Rotate }

func (s *testScreen) SetTitle(title string) {
	s.mu.Lock()
	s.titles = append(s.titles, title)
	s.mu.Unlock()
}

func runCamScreen(t *testing.T, cam *fakecam.Server, open func(viewer.Options) (viewer.Screen, error), args ...string) (string, string, int) {
	t.Helper()
	ep := cam.Endpoint()
	full := append([]string{"--host", ep.Host, "--port", strconv.Itoa(ep.Port), "--timeout", "2s"}, args...)
	var out, errb bytes.Buffer
	app := NewApp(Stdio{In: strings.NewReader(""), Out: &out, Err: &errb}, WithClock(func() time.Time { return fixedNow }), WithScreen(open))
	code := app.Run(context.Background(), full)
	return out.String(), errb.String(), code
}

func streamFixture(t *testing.T) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", "testdata", "streams", "testsrc_64x64_1s.ts"))
	require.NoError(t, err)
	return b
}

func TestStreamViewShowsPictures(t *testing.T) {
	cam := fakecam.New(t)
	port := freePort(t)
	cam.StreamPort = port
	cam.StreamFixture = streamFixture(t)
	cam.StreamPackets = 200
	scr := newTestScreen(25)
	open := func(o viewer.Options) (viewer.Screen, error) { scr.opts = o; return scr, nil }

	out, errOut, code := runCamScreen(t, cam, open, "stream", "view", "--udp-port", strconv.Itoa(port), "--idle-timeout", "2s")
	require.Equal(t, 0, code, errOut)
	assert.Contains(t, errOut, "close the window")
	assert.Contains(t, out, "frames")
	assert.Contains(t, out, "64x64")
	assert.GreaterOrEqual(t, scr.frames, 25)
	assert.Equal(t, 1, scr.formats, "unchanged SPS/PPS across GOPs must not reinstall the format")
	assert.Equal(t, "GoPro HERO9 preview", scr.opts.Title)
	assert.Equal(t, 0, scr.opts.Rotate)
	assert.False(t, cam.Streaming, "preview stream stopped when the window closed")
}

func TestStreamViewWebcamWithLensAndRotation(t *testing.T) {
	cam := fakecam.New(t)
	port := freePort(t)
	cam.StreamPort = port
	cam.StreamFixture = streamFixture(t)
	cam.StreamPackets = 200
	scr := newTestScreen(5)
	open := func(o viewer.Options) (viewer.Screen, error) { scr.opts = o; return scr, nil }

	out, errOut, code := runCamScreen(t, cam, open, "stream", "view", "--webcam", "--res", "1080", "--fov", "linear", "--rotate", "180",
		"--udp-port", strconv.Itoa(port), "--output", "plain")
	require.Equal(t, 0, code, errOut)
	assert.Equal(t, "GoPro HERO9 webcam 1080", scr.opts.Title)
	assert.Equal(t, 180, scr.opts.Rotate)
	frames, err := strconv.Atoi(strings.TrimSpace(out))
	require.NoError(t, err)
	assert.GreaterOrEqual(t, frames, 5)
	reqs := strings.Join(cam.Snapshot(), "\n")
	assert.Contains(t, reqs, "/gopro/camera/setting?setting=43&option=4", "lens applied")
	assert.Contains(t, reqs, "/gopro/webcam/start?res=12&fov=4&port="+strconv.Itoa(port))
	assert.Equal(t, 1, cam.WebcamStatus, "webcam stopped afterwards")
}

func TestStreamViewUnsupportedPlatform(t *testing.T) {
	cam := fakecam.New(t)
	port := freePort(t)
	cam.StreamPort = port
	cam.StreamPackets = 0
	open := func(viewer.Options) (viewer.Screen, error) { return nil, viewer.ErrUnsupported }
	_, errOut, code := runCamScreen(t, cam, open, "stream", "view", "--udp-port", strconv.Itoa(port))
	assert.Equal(t, 69, code)
	assert.Contains(t, errOut, "only available on macOS")
	assert.False(t, cam.Streaming, "stream stopped even though no window opened")
}

func TestStreamViewNoDataIsTempFail(t *testing.T) {
	cam := fakecam.New(t)
	port := freePort(t)
	cam.StreamPort = port
	cam.StreamPackets = 0
	scr := newTestScreen(0)
	open := func(viewer.Options) (viewer.Screen, error) { return scr, nil }
	_, errOut, code := runCamScreen(t, cam, open, "stream", "view", "--udp-port", strconv.Itoa(port), "--idle-timeout", "200ms")
	assert.Equal(t, 75, code)
	assert.Contains(t, errOut, "no data")
}

func TestStreamViewUsageErrors(t *testing.T) {
	cam := fakecam.New(t)
	cam.StreamPackets = 0
	open := func(viewer.Options) (viewer.Screen, error) { return newTestScreen(0), nil }
	_, errOut, code := runCamScreen(t, cam, open, "stream", "view", "--rotate", "45")
	assert.Equal(t, 64, code)
	assert.Contains(t, errOut, "rotate")
	_, _, code = runCamScreen(t, cam, open, "stream", "view", "--webcam", "--res", "4k")
	assert.Equal(t, 64, code)
}

func TestStreamViewReconnectsWhenStreamStops(t *testing.T) {
	cam := fakecam.New(t)
	port := freePort(t)
	cam.StreamPort = port
	cam.StreamFixture = streamFixture(t)
	cam.StreamPackets = 20   // ~1.4 fixture loops ≈ 40 pictures, then silence
	scr := newTestScreen(70) // needs a second session to get there
	open := func(o viewer.Options) (viewer.Screen, error) { scr.opts = o; return scr, nil }

	out, errOut, code := runCamScreen(t, cam, open, "stream", "view", "--webcam", "--udp-port", strconv.Itoa(port),
		"--idle-timeout", "300ms", "--reconnect-wait", "100ms", "--output", "json")
	require.Equal(t, 0, code, errOut)
	assert.Equal(t, 1, strings.Count(errOut, "reconnecting"), "announced once per outage, not per attempt")
	assert.Contains(t, errOut, "reconnected after")
	assert.Contains(t, out, `"reconnects": 1`)
	assert.GreaterOrEqual(t, scr.frames, 70)
	assert.Contains(t, strings.Join(scr.titles, "|"), "(reconnecting)")
	assert.Equal(t, "GoPro HERO9 webcam", scr.titles[len(scr.titles)-1], "title restored once streaming again")
	starts := 0
	for _, r := range cam.Snapshot() {
		if strings.HasPrefix(r, "GET /gopro/webcam/start") {
			starts++
		}
	}
	assert.Equal(t, 2, starts, "one start per session")
	assert.Equal(t, 1, cam.WebcamStatus, "stopped at the end")
}

func TestStreamViewReconnectDisabledEndsWithStream(t *testing.T) {
	cam := fakecam.New(t)
	port := freePort(t)
	cam.StreamPort = port
	cam.StreamFixture = streamFixture(t)
	cam.StreamPackets = 20
	scr := newTestScreen(0) // never closes itself
	open := func(viewer.Options) (viewer.Screen, error) { return scr, nil }

	out, errOut, code := runCamScreen(t, cam, open, "stream", "view", "--udp-port", strconv.Itoa(port),
		"--idle-timeout", "300ms", "--reconnect=false", "--output", "json")
	require.Equal(t, 0, code, errOut)
	assert.NotContains(t, errOut, "reconnecting")
	assert.Contains(t, out, `"reconnects": 0`)
	assert.Positive(t, scr.frames)
}

func TestStreamViewReconnectGivesUpAfterTimeout(t *testing.T) {
	cam := fakecam.New(t)
	port := freePort(t)
	cam.StreamPort = port
	cam.StreamFixture = streamFixture(t)
	cam.StreamPackets = 10
	scr := newTestScreen(0)
	open := func(viewer.Options) (viewer.Screen, error) { return scr, nil }
	// After the first session the camera disappears for good.
	go func() {
		time.Sleep(400 * time.Millisecond)
		cam.Close()
	}()
	_, errOut, code := runCamScreen(t, cam, open, "stream", "view", "--udp-port", strconv.Itoa(port),
		"--idle-timeout", "300ms", "--reconnect-wait", "100ms", "--reconnect-timeout", "1s")
	assert.Equal(t, 74, code)
	assert.Contains(t, errOut, "did not come back")
}
