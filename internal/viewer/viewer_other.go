//go:build !(darwin && cgo)

package viewer

// Supported reports whether this build has a native viewer.
const Supported = false

// Open always fails on this platform.
func Open(Options) (Screen, error) { return nil, ErrUnsupported }
