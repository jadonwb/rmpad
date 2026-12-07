//go:build linux

package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"github.com/jadonwb/rmpad/internal/protocol"
	"github.com/jadonwb/rmpad/internal/transform"
)

const (
	uiDevCreate  = 0x5501
	uiDevDestroy = 0x5502
	uiDevSetup   = 0x405C5503
	uiAbsSetup   = 0x401C5504
	uiSetEvBit   = 0x40045564
	uiSetKeyBit  = 0x40045565
	uiSetAbsBit  = 0x40045567
	uiSetPropBit = 0x4004556E

	busVirtual      = 0x06
	inputPropDirect = 0x01
	inputPropPtr    = 0x00

	btnToolPen    = 320
	btnToolRubber = 321
	btnTouch      = 330
	btnStylus     = 331
	btnStylus2    = 332

	synReport = 0
)

var penKeys = []uintptr{
	btnToolPen,
	btnToolRubber,
	btnTouch,
	btnStylus,
	btnStylus2,
}

type uinputAbsSetup struct {
	Code       uint16
	Pad        uint16
	Value      int32
	Minimum    int32
	Maximum    int32
	Fuzz       int32
	Flat       int32
	Resolution int32
}

type uinputSetup struct {
	BusType      uint16
	Vendor       uint16
	Product      uint16
	Version      uint16
	Name         [80]byte
	FFEffectsMax uint32
}

type rawEvent struct {
	evType uint16
	code   uint16
	value  int32
}

// toolTransitionFilter splits same-frame BTN_TOOL_PEN <-> BTN_TOOL_RUBBER
// switches across a SYN_REPORT boundary. libinput's tablet_update_tool_state
// uses ffs(changed) and only processes one changed tool bit per SYN_REPORT,
// silently dropping BTN_TOOL_RUBBER=1 if BTN_TOOL_PEN=0 is in the same frame.
type toolTransitionFilter struct {
	activeTool     uint16
	pendingToolOff bool
}

func (f *toolTransitionFilter) reset() {
	f.activeTool = 0
	f.pendingToolOff = false
}

func (f *toolTransitionFilter) process(evType, code uint16, value int32, out func(evType, code uint16, value int32) error) error {
	if evType == transform.EvKey && isToolKey(code) {
		if value == 0 {
			if f.activeTool == code {
				f.activeTool = 0
			}
			f.pendingToolOff = true
			return out(evType, code, 0)
		}
		if f.activeTool != 0 && f.activeTool != code {
			if err := out(transform.EvKey, f.activeTool, 0); err != nil {
				return err
			}
			f.activeTool = 0
			f.pendingToolOff = true
		}
		if f.pendingToolOff {
			if err := out(transform.EvSyn, synReport, 0); err != nil {
				return err
			}
			f.pendingToolOff = false
		}
		f.activeTool = code
		return out(evType, code, value)
	}
	if evType == transform.EvSyn && code == synReport {
		f.pendingToolOff = false
	}
	return out(evType, code, value)
}

type uinputTablet struct {
	file    *os.File
	name    string
	evSize  int
	typeOff int
	evBuf   []byte
	filter  toolTransitionFilter
}

func ioctl(fd, req, arg uintptr) error {
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, fd, req, arg)
	if errno != 0 {
		return errno
	}
	return nil
}

func openUInputTablet(name string, h protocol.Handshake) (*uinputTablet, error) {
	f, err := os.OpenFile("/dev/uinput", os.O_WRONLY|syscall.O_NONBLOCK, 0)
	if err != nil {
		return nil, fmt.Errorf("open /dev/uinput: %w (ensure your user has rw access to /dev/uinput)", err)
	}

	fd := f.Fd()
	fail := func(step string, err error) (*uinputTablet, error) {
		_ = f.Close()
		return nil, fmt.Errorf("uinput %s: %w", step, err)
	}

	for _, bit := range []uintptr{uintptr(transform.EvSyn), uintptr(transform.EvKey), uintptr(transform.EvAbs)} {
		if err := ioctl(fd, uiSetEvBit, bit); err != nil {
			return fail("UI_SET_EVBIT", err)
		}
	}
	if err := ioctl(fd, uiSetPropBit, inputPropPtr); err != nil {
		return fail("UI_SET_PROPBIT", err)
	}
	for _, key := range penKeys {
		if err := ioctl(fd, uiSetKeyBit, key); err != nil {
			return fail("UI_SET_KEYBIT", err)
		}
	}

	maxPress := h.MaxPressure
	if maxPress <= 0 {
		maxPress = 4096
	}
	maxDist := h.MaxDistance
	if maxDist <= 0 {
		maxDist = 65535
	}
	tiltMin, tiltMax := int32(h.TiltMin), int32(h.TiltMax)
	if tiltMax <= tiltMin {
		tiltMin, tiltMax = -9000, 9000
	}

	axes := []uinputAbsSetup{
		{Code: transform.AbsX, Minimum: 0, Maximum: transform.NormalizedMax, Resolution: 100},
		{Code: transform.AbsY, Minimum: 0, Maximum: transform.NormalizedMax, Resolution: 100},
		{Code: transform.AbsPressure, Minimum: 0, Maximum: maxPress},
		{Code: transform.AbsDistance, Minimum: 0, Maximum: maxDist},
		{Code: transform.AbsTiltX, Minimum: tiltMin, Maximum: tiltMax},
		{Code: transform.AbsTiltY, Minimum: tiltMin, Maximum: tiltMax},
	}
	for _, ax := range axes {
		if err := ioctl(fd, uiSetAbsBit, uintptr(ax.Code)); err != nil {
			return fail("UI_SET_ABSBIT", err)
		}
		if err := ioctl(fd, uiAbsSetup, uintptr(unsafe.Pointer(&ax))); err != nil {
			return fail("UI_ABS_SETUP", err)
		}
	}

	var setup uinputSetup
	setup.BusType = busVirtual
	setup.Vendor = 0x256C
	setup.Product = 0x006E
	setup.Version = 1
	copy(setup.Name[:79], name)

	if err := ioctl(fd, uiDevSetup, uintptr(unsafe.Pointer(&setup))); err != nil {
		return fail("UI_DEV_SETUP", err)
	}
	if err := ioctl(fd, uiDevCreate, 0); err != nil {
		return fail("UI_DEV_CREATE", err)
	}

	tvSize := int(unsafe.Sizeof(syscall.Timeval{}))
	return &uinputTablet{
		file:    f,
		name:    name,
		evSize:  tvSize + 8,
		typeOff: tvSize,
		evBuf:   make([]byte, tvSize+8),
	}, nil
}

func isToolKey(code uint16) bool {
	return code == btnToolPen || code == btnToolRubber
}

func (t *uinputTablet) emitRaw(evType, code uint16, value int32) error {
	clear(t.evBuf)
	binary.LittleEndian.PutUint16(t.evBuf[t.typeOff:t.typeOff+2], evType)
	binary.LittleEndian.PutUint16(t.evBuf[t.typeOff+2:t.typeOff+4], code)
	binary.LittleEndian.PutUint32(t.evBuf[t.typeOff+4:t.typeOff+8], uint32(value))
	_, err := t.file.Write(t.evBuf)
	return err
}

func (t *uinputTablet) Emit(evType, code uint16, value int32) error {
	return t.filter.process(evType, code, value, t.emitRaw)
}

func (t *uinputTablet) ReleaseAll() {
	for _, key := range penKeys {
		_ = t.emitRaw(transform.EvKey, uint16(key), 0)
	}
	_ = t.emitRaw(transform.EvAbs, transform.AbsPressure, 0)
	_ = t.emitRaw(transform.EvSyn, synReport, 0)
	t.filter.reset()
}

func (t *uinputTablet) Close() error {
	if t == nil || t.file == nil {
		return nil
	}
	t.ReleaseAll()
	_ = ioctl(t.file.Fd(), uiDevDestroy, 0)
	err := t.file.Close()
	t.file = nil
	return err
}
