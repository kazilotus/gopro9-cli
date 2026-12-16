// Package viewer shows a live H.264 stream in a native window with the
// shortest path the platform offers. On macOS that is AVSampleBufferDisplayLayer:
// compressed samples go straight to the hardware decoder and each picture is
// displayed the moment it is decoded, with no reordering or presentation
// queue in between. Other platforms report ErrUnsupported.
//
// Open and Run must be called from the process's main thread (Cocoa requires
// it); cmd/gopro9 locks the main goroutine to the main thread for this
// reason. SetParameterSets and Enqueue may be called from any goroutine.
package viewer

import "errors"

// Options configure the window.
type Options struct {
	// Title is the window title.
	Title string
	// Rotate turns the picture clockwise by 0, 90, 180 or 270 degrees.
	Rotate int
}

// ValidRotation reports whether degrees is one of the supported rotations.
func ValidRotation(degrees int) bool {
	return degrees == 0 || degrees == 90 || degrees == 180 || degrees == 270
}

// ErrUnsupported is returned by Open where no native viewer exists.
var ErrUnsupported = errors.New("viewer: native display is only available on macOS builds with cgo (use `stream play` with an external player)")

// ErrNeedKeyframe is returned by Enqueue after the decoder reset; the caller
// should skip frames until the next IDR picture.
var ErrNeedKeyframe = errors.New("viewer: decoder reset, waiting for a keyframe")

// Screen is an open viewer window.
type Screen interface {
	// SetParameterSets installs the SPS and PPS (raw NAL units, no start
	// code) every following sample is decoded with. Call it again whenever
	// they change.
	SetParameterSets(sps, pps []byte) error
	// Enqueue submits one coded picture as length-prefixed (AVCC) NAL units.
	Enqueue(avcc []byte) error
	// Run drives the window until it is closed by the user or Close. It
	// blocks and must run on the main thread.
	Run() error
	// Close asks Run to return. Safe to call from any goroutine, more than once.
	Close()
	// Size reports the coded picture size once parameter sets are known.
	Size() (width, height int)
	// Rotate turns the picture to the given clockwise angle (0, 90, 180, 270).
	Rotate(degrees int) error
	// Rotation reports the current clockwise angle.
	Rotation() int
	// SetTitle changes the window title (used to show "reconnecting").
	SetTitle(title string)
}
