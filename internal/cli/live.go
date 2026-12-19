package cli

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"strconv"
	"time"

	"github.com/spf13/cobra"

	"github.com/kazilotus/gopro9-cli/internal/cli/render"
	"github.com/kazilotus/gopro9-cli/internal/exitcode"
	"github.com/kazilotus/gopro9-cli/internal/liveview"
	"github.com/kazilotus/gopro9-cli/internal/viewer"
	"github.com/kazilotus/gopro9-cli/pkg/gopro"
	"github.com/kazilotus/gopro9-cli/pkg/gopro/settings"
	"github.com/kazilotus/gopro9-cli/pkg/gopro/stream"
	"github.com/kazilotus/gopro9-cli/pkg/gopro/webcam"
)

// --- webcam ---------------------------------------------------------------

type webcamStateResult struct {
	webcam.State `yaml:",inline"`
}

func (r webcamStateResult) Headers() []string { return nil }
func (r webcamStateResult) Rows() [][]string {
	return render.KV{{"status", r.Status.String()}, {"error", r.Error.String()}}.Rows()
}
func (r webcamStateResult) Plain() string { return r.Status.String() }

type webcamVersionResult struct {
	webcam.Version `yaml:",inline"`
}

func (r webcamVersionResult) Headers() []string { return nil }
func (r webcamVersionResult) Rows() [][]string {
	return render.KV{
		{"version", strconv.Itoa(r.Version.Version)},
		{"usb 3.1 compatible", strconv.FormatBool(r.USB31Compatible)},
		{"max lens support", strconv.FormatBool(r.MaxLensSupport)},
	}.Rows()
}
func (r webcamVersionResult) Plain() string { return strconv.Itoa(r.Version.Version) }

func (a *App) newWebcamCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "webcam",
		Short: "Use the camera as a USB webcam (MPEG-TS over UDP)",
		Long: `Webcam mode streams MPEG-TS to this host on UDP port 8554. Start it, then open
the stream with "gopro9 stream play" or point ffplay/OBS at udp://@:8554.
"stop" pauses streaming but stays in webcam mode; "exit" returns the camera
to normal operation.`,
	}
	var (
		res  webcam.Resolution
		fov  webcam.FOV
		port int
	)
	start := &cobra.Command{
		Use:   "start",
		Short: "Start streaming at full power",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			opts := webcam.StartOptions{Resolution: res, FOV: fov, HasFOV: cmd.Flags().Changed("fov"), Port: port}
			return a.webcamAction(cmd, cam, "webcam start", func(ctx context.Context) error {
				return cam.Webcam.StartWithLens(ctx, opts, webcamLensGetter(cam), webcamLensSetter(cam))
			})
		},
	}
	start.Flags().Var(&res, "res", "output resolution (default: camera's choice)")
	start.Flags().Var(&fov, "fov", "digital lens (applied by stop → set lens → start, the only sequence the HERO9 honours)")
	start.Flags().IntVar(&port, "udp-port", 0, "UDP port on this host the camera should stream to (default 8554)")
	preview := &cobra.Command{
		Use:   "preview",
		Short: "Start the low-power preview stream",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			return a.webcamAction(cmd, cam, "webcam preview", cam.Webcam.Preview)
		},
	}
	stop := &cobra.Command{
		Use:   "stop",
		Short: "Stop streaming (stay in webcam mode)",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			return a.webcamAction(cmd, cam, "webcam stop", cam.Webcam.Stop)
		},
	}
	exit := &cobra.Command{
		Use:   "exit",
		Short: "Leave webcam mode",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			return a.webcamAction(cmd, cam, "webcam exit", cam.Webcam.Exit)
		},
	}
	status := &cobra.Command{
		Use:   "status",
		Short: "Show webcam state and last error",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			st, err := cam.Webcam.Status(cmd.Context())
			if err != nil {
				return wrapCameraErr(err)
			}
			return a.print(cmd, webcamStateResult{State: st})
		},
	}
	version := &cobra.Command{
		Use:   "version",
		Short: "Show the webcam feature version",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			v, err := cam.Webcam.Version(cmd.Context())
			if err != nil {
				return wrapCameraErr(err)
			}
			return a.print(cmd, webcamVersionResult{Version: v})
		},
	}
	cmd.AddCommand(start, preview, stop, exit, status, version)
	return cmd
}

// webcamLensGetter reads the camera's webcam-digital-lenses setting (id 43),
// whose values coincide with webcam.FOV.
func webcamLensGetter(cam *gopro.Camera) func(context.Context) (webcam.FOV, error) {
	return func(ctx context.Context) (webcam.FOV, error) {
		opt, err := cam.OGP.GetSetting(ctx, settings.SettingWebcamDigitalLenses)
		if err != nil {
			return 0, err
		}
		return webcam.FOV(opt.Value()), nil
	}
}

// webcamLensSetter writes the webcam-digital-lenses setting.
func webcamLensSetter(cam *gopro.Camera) func(context.Context, webcam.FOV) error {
	return func(ctx context.Context, f webcam.FOV) error {
		return cam.OGP.SetSetting(ctx, settings.WebcamDigitalLenses(f))
	}
}

// webcamAction runs a webcam command and reports the resulting state, turning
// a camera-side webcam error into a non-zero exit.
func (a *App) webcamAction(cmd *cobra.Command, cam *gopro.Camera, action string, fn func(context.Context) error) error {
	if err := fn(cmd.Context()); err != nil {
		return wrapCameraErr(err)
	}
	st, err := cam.Webcam.Status(cmd.Context())
	if err != nil {
		return wrapCameraErr(err)
	}
	if st.Error != webcam.ErrNone {
		return &cameraError{err: fmt.Errorf("%s: camera reported webcam error %q", action, st.Error), code: exitcode.TempFail}
	}
	return a.print(cmd, webcamStateResult{State: st})
}

// --- stream ---------------------------------------------------------------

type streamStats struct {
	stream.Stats `yaml:",inline"`
	Dest         string  `json:"dest,omitempty" yaml:"dest,omitempty"`
	Mbps         float64 `json:"mbps" yaml:"mbps"`
}

func (r streamStats) Headers() []string { return nil }
func (r streamStats) Rows() [][]string {
	kv := render.KV{
		{"packets", strconv.FormatInt(r.Packets, 10)},
		{"bytes", humanBytes(r.Bytes)},
		{"duration", r.Duration.Round(time.Millisecond).String()},
		{"bitrate", fmt.Sprintf("%.2f Mbit/s", r.Mbps)},
	}
	if r.Dest != "" {
		kv = append(kv, [2]string{"dest", r.Dest})
	}
	return kv.Rows()
}
func (r streamStats) Plain() string { return r.Dest }

func (a *App) newStreamCommand() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "stream",
		Short: "Receive the preview or webcam stream: play it, record it, or just start/stop it",
		Long: `The camera pushes MPEG-TS over UDP to this host. "start"/"stop" only toggle the
low-resolution preview stream on the camera. "play" and "record" additionally
open the UDP port here, start the stream, and stop it again when done; "view"
does the same into a native low-latency window (macOS).
Use --webcam to drive the full-resolution webcam stream instead of the preview.`,
	}
	var port int
	cmd.PersistentFlags().IntVar(&port, "udp-port", stream.DefaultPort, "UDP port on this host that receives the stream")

	start := &cobra.Command{
		Use:   "start",
		Short: "Ask the camera to start the preview stream",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			if err := cam.Stream.Start(cmd.Context(), portParam(port)); err != nil {
				return wrapCameraErr(err)
			}
			return a.print(cmd, okResult{Action: "stream start", Detail: stream.URL(port)})
		},
	}
	stop := &cobra.Command{
		Use:   "stop",
		Short: "Ask the camera to stop the preview stream",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			if err := cam.Stream.Stop(cmd.Context()); err != nil {
				return wrapCameraErr(err)
			}
			return a.print(cmd, okResult{Action: "stream stop"})
		},
	}

	var (
		useWebcam bool
		res       webcam.Resolution
		fov       webcam.FOV
		player    string
		duration  time.Duration
		out       string
		idle      time.Duration
	)
	play := &cobra.Command{
		Use:   "play",
		Short: "Start the stream and open it in ffplay, mpv or vlc",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			p, err := stream.FindPlayer(player)
			if err != nil {
				return &cameraError{err: err, code: exitcode.Unavailable}
			}
			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			stopFn, err := a.startLive(cmd.Context(), cam, liveOptions{webcam: useWebcam, res: res, fov: fov, hasFOV: cmd.Flags().Changed("fov"), port: port})
			if err != nil {
				return err
			}
			defer stopFn()
			proc := p.Command(cmd.Context(), stream.URL(port))
			proc.Stdout, proc.Stderr = cmd.ErrOrStderr(), cmd.ErrOrStderr()
			if !a.opts.Quiet {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "opening %s with %s (close the player to stop)\n", stream.URL(port), p.Name)
			}
			if err := proc.Run(); err != nil && cmd.Context().Err() == nil {
				return &cameraError{err: fmt.Errorf("%s: %w", p.Name, err), code: exitcode.Software}
			}
			return nil
		},
	}
	play.Flags().StringVar(&player, "player", "", "player binary: ffplay, mpv or vlc (default: first found)")
	play.Flags().BoolVar(&useWebcam, "webcam", false, "use the full-resolution webcam stream instead of the preview")
	play.Flags().Var(&res, "res", "webcam resolution when --webcam is set")
	play.Flags().Var(&fov, "fov", "webcam digital lens when --webcam is set")

	record := &cobra.Command{
		Use:   "record",
		Short: "Start the stream and save the raw MPEG-TS to a file",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if out == "" {
				return newUsageError("--out is required")
			}
			conn, err := stream.Listen(port)
			if err != nil {
				return &cameraError{err: err, code: exitcode.Unavailable}
			}
			defer func() { _ = conn.Close() }()
			f, err := os.Create(out)
			if err != nil {
				return &cameraError{err: err, code: exitcode.IOErr}
			}
			defer func() { _ = f.Close() }()
			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			stopFn, err := a.startLive(cmd.Context(), cam, liveOptions{webcam: useWebcam, res: res, fov: fov, hasFOV: cmd.Flags().Changed("fov"), port: port})
			if err != nil {
				return err
			}
			defer stopFn()
			stats, err := stream.Receive(cmd.Context(), conn, f, stream.ReceiveOptions{Port: port, IdleTimeout: idle, MaxDuration: duration})
			if err != nil && !errors.Is(err, context.Canceled) {
				if errors.Is(err, stream.ErrNoData) {
					return &cameraError{err: err, code: exitcode.TempFail}
				}
				return &cameraError{err: err, code: exitcode.IOErr}
			}
			return a.print(cmd, streamStats{Stats: stats, Dest: out, Mbps: stats.Bitrate() / 1e6})
		},
	}
	record.Flags().StringVar(&out, "out", "", "output .ts file")
	record.Flags().DurationVar(&duration, "duration", 0, "stop after this long (default: until Ctrl-C)")
	record.Flags().DurationVar(&idle, "idle-timeout", 5*time.Second, "give up when no packets arrive for this long")
	record.Flags().BoolVar(&useWebcam, "webcam", false, "use the full-resolution webcam stream instead of the preview")
	record.Flags().Var(&res, "res", "webcam resolution when --webcam is set")
	record.Flags().Var(&fov, "fov", "webcam digital lens when --webcam is set")

	cmd.AddCommand(start, stop, play, record, a.newStreamViewCommand(&port))
	return cmd
}

func portParam(port int) int {
	if port == stream.DefaultPort {
		return 0 // let the camera use its default; HERO9 may not accept the parameter
	}
	return port
}

// liveOptions say which live stream to start and how.
type liveOptions struct {
	webcam bool
	res    webcam.Resolution
	fov    webcam.FOV
	hasFOV bool
	port   int
}

// startLive starts either the preview stream or the webcam and returns a stop
// function that always runs with a short grace context.
func (a *App) startLive(ctx context.Context, cam *gopro.Camera, o liveOptions) (func(), error) {
	var startErr error
	switch {
	case o.webcam && o.hasFOV:
		opts := webcam.StartOptions{Resolution: o.res, FOV: o.fov, HasFOV: true, Port: portParam(o.port)}
		startErr = cam.Webcam.StartWithLens(ctx, opts, webcamLensGetter(cam), webcamLensSetter(cam))
	case o.webcam:
		startErr = cam.Webcam.Start(ctx, webcam.StartOptions{Resolution: o.res, Port: portParam(o.port)})
	default:
		startErr = cam.Stream.Start(ctx, portParam(o.port))
	}
	if startErr != nil {
		return nil, wrapCameraErr(startErr)
	}
	return func() {
		grace := 3 * time.Second
		if o.webcam {
			grace = webcam.ModeSwitchTimeout
		}
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), grace)
		defer cancel()
		if o.webcam {
			_ = cam.Webcam.Stop(sctx)
			return
		}
		_ = cam.Stream.Stop(sctx)
	}, nil
}

// --- stream view -----------------------------------------------------------

type viewStats struct {
	liveview.Stats `yaml:",inline"`
	Width          int           `json:"width" yaml:"width"`
	Height         int           `json:"height" yaml:"height"`
	Reconnects     int64         `json:"reconnects" yaml:"reconnects"`
	Packets        int64         `json:"packets" yaml:"packets"`
	Bytes          int64         `json:"bytes" yaml:"bytes"`
	Duration       time.Duration `json:"duration" yaml:"duration"`
	Mbps           float64       `json:"mbps" yaml:"mbps"`
}

func (r viewStats) Headers() []string { return nil }
func (r viewStats) Rows() [][]string {
	kv := render.KV{
		{"frames", strconv.FormatInt(r.Frames, 10)},
		{"keyframes", strconv.FormatInt(r.Keyframes, 10)},
		{"skipped", strconv.FormatInt(r.Skipped, 10)},
		{"size", fmt.Sprintf("%dx%d", r.Width, r.Height)},
		{"reconnects", strconv.FormatInt(r.Reconnects, 10)},
		{"packets", strconv.FormatInt(r.Packets, 10)},
		{"bytes", humanBytes(r.Bytes)},
		{"duration", r.Duration.Round(time.Millisecond).String()},
		{"bitrate", fmt.Sprintf("%.2f Mbit/s", r.Mbps)},
	}
	return kv.Rows()
}
func (r viewStats) Plain() string { return strconv.FormatInt(r.Frames, 10) }

func (a *App) newStreamViewCommand(port *int) *cobra.Command {
	var (
		useWebcam     bool
		res           webcam.Resolution
		fov           webcam.FOV
		rotate        int
		idle          time.Duration
		reconnect     bool
		reconnectFor  time.Duration
		reconnectWait time.Duration
	)
	view := &cobra.Command{
		Use:   "view",
		Short: "Show the stream in a native low-latency window (macOS)",
		Long: `Open a window and hand the camera's H.264 straight to the system's hardware
decoder, showing every picture the moment it is decoded. There is no external
player and no buffering stage, so the only latency left is the camera's own
encoder. Close the window, press Esc, or hit Ctrl-C to stop; the camera stream
is stopped as well. Press r to turn the picture clockwise and R counter-clockwise.
If packets stop (cable pulled, camera restarted) the window stays open with
"reconnecting" in its title and the stream is restarted once the camera is back.
Native display exists on macOS builds; elsewhere use "stream play" with an
external player.`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !viewer.ValidRotation(rotate) {
				return newUsageError("--rotate must be 0, 90, 180 or 270")
			}
			conn, err := stream.Listen(*port)
			if err != nil {
				return &cameraError{err: err, code: exitcode.Unavailable}
			}
			defer func() { _ = conn.Close() }()
			bound := conn.LocalAddr().(*net.UDPAddr).Port //nolint:forcetypeassert // Listen always returns a UDP address
			live := liveOptions{webcam: useWebcam, res: res, fov: fov, hasFOV: cmd.Flags().Changed("fov"), port: bound}

			cam, err := a.connect(cmd.Context())
			if err != nil {
				return err
			}
			stopFn, err := a.startLive(cmd.Context(), cam, live)
			if err != nil {
				return err
			}
			streaming := true
			defer func() {
				if streaming {
					stopFn()
				}
			}()

			title := "GoPro HERO9 preview"
			if useWebcam {
				title = "GoPro HERO9 webcam"
				if cmd.Flags().Changed("res") {
					title += " " + res.String()
				}
			}
			scr, err := a.openScreen(viewer.Options{Title: title, Rotate: rotate})
			if err != nil {
				if errors.Is(err, viewer.ErrUnsupported) {
					return &cameraError{err: err, code: exitcode.Unavailable}
				}
				return &cameraError{err: err, code: exitcode.Software}
			}
			rctx, cancel := context.WithCancel(cmd.Context())
			defer cancel()
			feed := liveview.New(scr)
			var (
				total      stream.Stats
				reconnects int64
				recvErr    error
				done       = make(chan struct{})
			)
			// Printed before the session goroutine starts so stderr has a
			// single writer at any time (the goroutine while the window runs).
			if !a.opts.Quiet {
				_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "viewing (close the window or press Esc to stop)")
			}
			go func() {
				defer close(done)
				defer scr.Close()
				var stats stream.Stats
				stats, recvErr = stream.Receive(rctx, conn, feed, stream.ReceiveOptions{IdleTimeout: idle})
				total = addStats(total, stats)
				if !reconnect || rctx.Err() != nil || stats.Packets == 0 || feed.Err() != nil {
					return
				}
				// The stream went quiet after delivering pictures: keep the
				// window and bring the camera back.
				lost := time.Now()
				announce := func() {
					scr.SetTitle(title + " (reconnecting)")
					streaming = false
					if !a.opts.Quiet {
						_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s stream stopped after %d packets; reconnecting until the camera answers\n", time.Now().Format("15:04:05"), stats.Packets)
					}
				}
				announce()
				for rctx.Err() == nil {
					if reconnectFor > 0 && time.Since(lost) > reconnectFor {
						recvErr = fmt.Errorf("stream view: camera did not come back within %s", reconnectFor)
						return
					}
					select {
					case <-rctx.Done():
						return
					case <-time.After(reconnectWait):
					}
					newCam, cerr := a.connect(rctx)
					if cerr != nil {
						continue
					}
					newStop, serr := a.startLive(rctx, newCam, live)
					if serr != nil {
						continue
					}
					stopFn, streaming = newStop, true
					reconnects++
					feed.Reset()
					scr.SetTitle(title)
					if !a.opts.Quiet {
						_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "%s reconnected after %s\n", time.Now().Format("15:04:05"), time.Since(lost).Round(time.Second))
					}
					stats, recvErr = stream.Receive(rctx, conn, feed, stream.ReceiveOptions{IdleTimeout: idle})
					total = addStats(total, stats)
					if rctx.Err() != nil || feed.Err() != nil {
						return
					}
					lost = time.Now()
					announce()
				}
			}()
			_ = scr.Run()
			cancel()
			<-done
			feed.Flush()
			if recvErr != nil && !errors.Is(recvErr, context.Canceled) {
				switch {
				case errors.Is(recvErr, stream.ErrNoData):
					return &cameraError{err: recvErr, code: exitcode.TempFail}
				case feed.Err() != nil:
					return &cameraError{err: recvErr, code: exitcode.Software}
				default:
					return &cameraError{err: recvErr, code: exitcode.IOErr}
				}
			}
			w, h := scr.Size()
			return a.print(cmd, viewStats{Stats: feed.Stats(), Width: w, Height: h, Reconnects: reconnects, Packets: total.Packets, Bytes: total.Bytes, Duration: total.Duration, Mbps: total.Bitrate() / 1e6})
		},
	}
	view.Flags().BoolVar(&useWebcam, "webcam", false, "use the full-resolution webcam stream instead of the preview")
	view.Flags().Var(&res, "res", "webcam resolution when --webcam is set")
	view.Flags().Var(&fov, "fov", "webcam digital lens when --webcam is set")
	view.Flags().IntVar(&rotate, "rotate", 0, "rotate the picture clockwise: 0, 90, 180 or 270 (press r / R in the window to turn live)")
	view.Flags().DurationVar(&idle, "idle-timeout", 10*time.Second, "treat the stream as lost when no packets arrive for this long")
	view.Flags().BoolVar(&reconnect, "reconnect", true, "keep the window open and restart the stream when the camera comes back")
	view.Flags().DurationVar(&reconnectFor, "reconnect-timeout", 0, "give up reconnecting after this long (0 = until the window is closed)")
	view.Flags().DurationVar(&reconnectWait, "reconnect-wait", 2*time.Second, "pause between reconnect attempts")
	return view
}

// addStats merges a session's receive statistics into a running total.
func addStats(total, s stream.Stats) stream.Stats {
	total.Packets += s.Packets
	total.Bytes += s.Bytes
	total.Duration += s.Duration
	if total.FirstPacket == 0 {
		total.FirstPacket = s.FirstPacket
	}
	return total
}
