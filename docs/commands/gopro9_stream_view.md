## gopro9 stream view

Show the stream in a native low-latency window (macOS)

### Synopsis

Open a window and hand the camera's H.264 straight to the system's hardware
decoder, showing every picture the moment it is decoded. There is no external
player and no buffering stage, so the only latency left is the camera's own
encoder. Close the window, press Esc, or hit Ctrl-C to stop; the camera stream
is stopped as well. Press r to turn the picture clockwise and R counter-clockwise.
If packets stop (cable pulled, camera restarted) the window stays open with
"reconnecting" in its title and the stream is restarted once the camera is back.
Native display exists on macOS builds; elsewhere use "stream play" with an
external player.

```
gopro9 stream view [flags]
```

### Options

```
      --fov wide|narrow|superview|linear   webcam digital lens when --webcam is set (default wide)
  -h, --help                               help for view
      --idle-timeout duration              treat the stream as lost when no packets arrive for this long (default 10s)
      --reconnect                          keep the window open and restart the stream when the camera comes back (default true)
      --reconnect-timeout duration         give up reconnecting after this long (0 = until the window is closed)
      --reconnect-wait duration            pause between reconnect attempts (default 2s)
      --res 480|720|1080                   webcam resolution when --webcam is set
      --rotate int                         rotate the picture clockwise: 0, 90, 180 or 270 (press r / R in the window to turn live)
      --webcam                             use the full-resolution webcam stream instead of the preview
```

### Options inherited from parent commands

```
      --host string                    camera IP or hostname (default: auto-discover on the USB link)
      --output table|json|yaml|plain   output format (default table)
      --port int                       camera HTTP port (default 8080)
  -q, --quiet                          suppress progress and informational output
      --timeout duration               per-request timeout (default 5s)
      --udp-port int                   UDP port on this host that receives the stream (default 8554)
  -v, --verbose                        log HTTP requests to stderr
  -y, --yes                            assume yes for confirmations
```

### SEE ALSO

* [gopro9 stream](gopro9_stream.md)	 - Receive the preview or webcam stream: play it, record it, or just start/stop it

