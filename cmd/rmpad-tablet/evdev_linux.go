//go:build linux

package main

import (
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"unsafe"

	"github.com/jadonwb/rmpad/internal/protocol"
)

const (
	// EVIOCGRAB = _IOW('E', 0x90, int)
	eviocGrab = 0x40044590
	// EVIOCGABS(abs) = _IOR('E', 0x40 + abs, struct input_absinfo)
	eviocGAbsBase = 0x80184540

	absX        = 0
	absY        = 1
	absPressure = 24
	absDistance = 25
	absTiltX    = 26
	absTiltY    = 27
)

type inputAbsInfo struct {
	Value      int32
	Minimum    int32
	Maximum    int32
	Fuzz       int32
	Flat       int32
	Resolution int32
}

type penDevice struct {
	file      *os.File
	path      string
	handshake protocol.Handshake
	grabbed   bool
	evSize    int
	typeOff   int
}

func detectPenDevice() string {
	if env := os.Getenv("RMPAD_DEVICE"); env != "" {
		return env
	}
	matches, _ := filepath.Glob("/sys/class/input/event*/device/name")
	for _, m := range matches {
		data, err := os.ReadFile(m)
		if err != nil {
			continue
		}
		name := strings.ToLower(strings.TrimSpace(string(data)))
		if strings.Contains(name, "elan marker") ||
			strings.Contains(name, "wacom i2c digitizer") ||
			strings.Contains(name, "stylus") ||
			strings.Contains(name, "pen") {
			evName := filepath.Base(filepath.Dir(filepath.Dir(m)))
			return filepath.Join("/dev/input", evName)
		}
	}
	// Fallback: Paper Pro uses event2, RM2 uses event1
	if _, err := os.Stat("/dev/input/event2"); err == nil {
		return "/dev/input/event2"
	}
	return "/dev/input/event1"
}

func openPenDevice(path string) (*penDevice, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}

	tvSize := int(unsafe.Sizeof(syscall.Timeval{}))
	d := &penDevice{
		file:    f,
		path:    path,
		evSize:  tvSize + 8,
		typeOff: tvSize,
	}

	d.handshake = d.queryGeometry()

	if err := d.setGrab(true); err != nil {
		f.Close()
		return nil, fmt.Errorf("EVIOCGRAB %s: %w", path, err)
	}
	return d, nil
}

func (d *penDevice) setGrab(grab bool) error {
	var arg uintptr
	if grab {
		arg = 1
	}
	_, _, errno := syscall.Syscall(syscall.SYS_IOCTL, d.file.Fd(), eviocGrab, arg)
	if errno != 0 {
		return errno
	}
	d.grabbed = grab
	return nil
}

func (d *penDevice) queryAbs(code uintptr) (inputAbsInfo, bool) {
	var info inputAbsInfo
	_, _, errno := syscall.Syscall(
		syscall.SYS_IOCTL,
		d.file.Fd(),
		eviocGAbsBase+code,
		uintptr(unsafe.Pointer(&info)),
	)
	if errno != 0 {
		return inputAbsInfo{}, false
	}
	return info, true
}

func (d *penDevice) queryGeometry() protocol.Handshake {
	// Paper Pro calibrated defaults if ioctl omits any field
	h := protocol.Handshake{
		MaxX:        11180,
		MaxY:        15340,
		ResX:        2832,
		ResY:        2064,
		MaxPressure: 4096,
		MaxDistance: 65535,
		TiltMin:     -9000,
		TiltMax:     9000,
		Orientation: protocol.OrientationPortrait,
	}
	if ax, ok := d.queryAbs(absX); ok && ax.Maximum > 0 {
		h.MaxX = ax.Maximum
		if ax.Resolution > 0 {
			h.ResX = ax.Resolution
		}
	}
	if ay, ok := d.queryAbs(absY); ok && ay.Maximum > 0 {
		h.MaxY = ay.Maximum
		if ay.Resolution > 0 {
			h.ResY = ay.Resolution
		}
	}
	if ap, ok := d.queryAbs(absPressure); ok && ap.Maximum > 0 {
		h.MaxPressure = ap.Maximum
	}
	if ad, ok := d.queryAbs(absDistance); ok && ad.Maximum > 0 {
		h.MaxDistance = ad.Maximum
	}
	if at, ok := d.queryAbs(absTiltX); ok && at.Maximum > at.Minimum {
		h.TiltMin = int16(at.Minimum)
		h.TiltMax = int16(at.Maximum)
	}
	return h
}

func (d *penDevice) readEvents(buf []byte, emit func(evType, code uint16, value int32)) error {
	n, err := d.file.Read(buf)
	if err != nil {
		return err
	}
	if n == 0 {
		return io.EOF
	}
	for off := 0; off+d.evSize <= n; off += d.evSize {
		base := off + d.typeOff
		evType := binary.LittleEndian.Uint16(buf[base : base+2])
		code := binary.LittleEndian.Uint16(buf[base+2 : base+4])
		value := int32(binary.LittleEndian.Uint32(buf[base+4 : base+8]))
		emit(evType, code, value)
	}
	return nil
}

func (d *penDevice) Close() error {
	if d.grabbed {
		_ = d.setGrab(false)
	}
	return d.file.Close()
}
