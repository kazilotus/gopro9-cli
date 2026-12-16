//go:build darwin && cgo

package viewer

/*
#cgo CFLAGS: -fobjc-arc -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Cocoa -framework AVFoundation -framework CoreMedia -framework QuartzCore
#include <stdlib.h>
#include "gv.h"
*/
import "C"

import (
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Supported reports whether this build has a native viewer.
const Supported = true

var opened atomic.Bool

type screen struct {
	mu     sync.Mutex
	width  int
	height int
}

// Open creates the window. Only one viewer per process is supported.
func Open(o Options) (Screen, error) {
	if !ValidRotation(o.Rotate) {
		return nil, fmt.Errorf("viewer: rotate must be 0, 90, 180 or 270, got %d", o.Rotate)
	}
	if !opened.CompareAndSwap(false, true) {
		return nil, errors.New("viewer: already open")
	}
	title := C.CString(o.Title)
	defer C.free(unsafe.Pointer(title))
	if rc := C.gv_init(title, C.int(o.Rotate)); rc != 0 {
		opened.Store(false)
		return nil, fmt.Errorf("viewer: window init failed (%d)", int(rc))
	}
	return &screen{}, nil
}

func (s *screen) SetParameterSets(sps, pps []byte) error {
	if len(sps) == 0 || len(pps) == 0 {
		return errors.New("viewer: empty parameter set")
	}
	var w, h C.int
	st := C.gv_set_format(
		(*C.uint8_t)(unsafe.Pointer(&sps[0])), C.size_t(len(sps)),
		(*C.uint8_t)(unsafe.Pointer(&pps[0])), C.size_t(len(pps)),
		&w, &h,
	)
	if st != 0 {
		return fmt.Errorf("viewer: format description rejected (OSStatus %d)", int(st))
	}
	s.mu.Lock()
	s.width, s.height = int(w), int(h)
	s.mu.Unlock()
	return nil
}

func (s *screen) Enqueue(avcc []byte) error {
	if len(avcc) == 0 {
		return nil
	}
	rc := int(C.gv_enqueue((*C.uint8_t)(unsafe.Pointer(&avcc[0])), C.size_t(len(avcc))))
	switch rc {
	case 0:
		return nil
	case 1:
		return ErrNeedKeyframe
	default:
		return fmt.Errorf("viewer: enqueue failed (OSStatus %d)", rc)
	}
}

func (s *screen) Run() error {
	C.gv_run()
	return nil
}

func (s *screen) Close() { C.gv_close() }

func (s *screen) Rotate(degrees int) error {
	if !ValidRotation(degrees) {
		return fmt.Errorf("viewer: rotate must be 0, 90, 180 or 270, got %d", degrees)
	}
	C.gv_set_rotation(C.int(degrees))
	return nil
}

func (s *screen) Rotation() int { return int(C.gv_rotation()) }

func (s *screen) SetTitle(title string) {
	ct := C.CString(title)
	defer C.free(unsafe.Pointer(ct))
	C.gv_set_title(ct)
}

func (s *screen) Size() (int, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.width, s.height
}
