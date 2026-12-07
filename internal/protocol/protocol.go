package protocol

import (
	"encoding/binary"
	"fmt"
	"io"
)

const (
	Version byte = 1

	DefaultPort = 2002

	MsgInputEvent  byte = 1
	MsgOrientation byte = 2

	HandshakeSize = 32
	FrameSize     = 12
)

var Magic = [4]byte{'R', 'M', 'P', 'D'}

// Orientation describes how the tablet is being held relative to its native
// upright portrait coordinate system (Paper Pro: 0,0 top-left, maxX,maxY bottom-right).
type Orientation uint8

const (
	OrientationPortrait        Orientation = 0 // Upright: power button top-left, USB-C bottom-left
	OrientationLandscapeCW     Orientation = 1 // Rotated 90° CW: USB-C & power button along top edge
	OrientationLandscapeCCW    Orientation = 2 // Rotated 90° CCW: USB-C & power button along bottom edge
	OrientationPortraitFlipped Orientation = 3 // Rotated 180°
)

func (o Orientation) String() string {
	switch o {
	case OrientationPortrait:
		return "portrait"
	case OrientationLandscapeCW:
		return "landscape"
	case OrientationLandscapeCCW:
		return "landscape-ccw"
	case OrientationPortraitFlipped:
		return "portrait-flipped"
	default:
		return "portrait"
	}
}

// ParseOrientation parses a user-facing orientation string.
func ParseOrientation(s string) (Orientation, error) {
	switch s {
	case "portrait":
		return OrientationPortrait, nil
	case "landscape", "landscape-cw":
		return OrientationLandscapeCW, nil
	case "landscape-ccw":
		return OrientationLandscapeCCW, nil
	case "portrait-flipped", "inverted":
		return OrientationPortraitFlipped, nil
	default:
		return OrientationPortrait, fmt.Errorf("unknown orientation %q (use portrait, landscape, landscape-ccw, or portrait-flipped)", s)
	}
}

// Handshake is sent once by the tablet immediately after a client connects.
type Handshake struct {
	MaxX        int32
	MaxY        int32
	ResX        int32
	ResY        int32
	MaxPressure int32
	MaxDistance int32
	TiltMin     int16
	TiltMax     int16
	Orientation Orientation
}

func (h Handshake) Encode() [HandshakeSize]byte {
	var buf [HandshakeSize]byte
	copy(buf[0:4], Magic[:])
	buf[4] = Version
	buf[5] = byte(h.Orientation)
	binary.LittleEndian.PutUint32(buf[6:10], uint32(h.MaxX))
	binary.LittleEndian.PutUint32(buf[10:14], uint32(h.MaxY))
	binary.LittleEndian.PutUint32(buf[14:18], uint32(h.ResX))
	binary.LittleEndian.PutUint32(buf[18:22], uint32(h.ResY))
	binary.LittleEndian.PutUint32(buf[22:26], uint32(h.MaxPressure))
	binary.LittleEndian.PutUint16(buf[26:28], uint16(h.TiltMin))
	binary.LittleEndian.PutUint16(buf[28:30], uint16(h.TiltMax))
	// buf[30:32] holds MaxDistance clamped to uint16 (Paper Pro = 65535)
	dist := h.MaxDistance
	if dist < 0 {
		dist = 0
	}
	if dist > 65535 {
		dist = 65535
	}
	binary.LittleEndian.PutUint16(buf[30:32], uint16(dist))
	return buf
}

func ReadHandshake(r io.Reader) (Handshake, error) {
	var buf [HandshakeSize]byte
	if _, err := io.ReadFull(r, buf[:]); err != nil {
		return Handshake{}, err
	}
	if buf[0] != Magic[0] || buf[1] != Magic[1] || buf[2] != Magic[2] || buf[3] != Magic[3] {
		return Handshake{}, fmt.Errorf("invalid rmpad handshake magic: %q", buf[0:4])
	}
	if buf[4] != Version {
		return Handshake{}, fmt.Errorf("unsupported rmpad protocol version: %d", buf[4])
	}
	return Handshake{
		Orientation: Orientation(buf[5]),
		MaxX:        int32(binary.LittleEndian.Uint32(buf[6:10])),
		MaxY:        int32(binary.LittleEndian.Uint32(buf[10:14])),
		ResX:        int32(binary.LittleEndian.Uint32(buf[14:18])),
		ResY:        int32(binary.LittleEndian.Uint32(buf[18:22])),
		MaxPressure: int32(binary.LittleEndian.Uint32(buf[22:26])),
		TiltMin:     int16(binary.LittleEndian.Uint16(buf[26:28])),
		TiltMax:     int16(binary.LittleEndian.Uint16(buf[28:30])),
		MaxDistance: int32(binary.LittleEndian.Uint16(buf[30:32])),
	}, nil
}

// Frame is a compact 12-byte wire frame carrying either a Linux input event
// (MsgInputEvent) or an orientation update (MsgOrientation).
type Frame struct {
	Kind  byte
	Type  uint16
	Code  uint16
	Value int32
}

func EncodeFrame(f Frame) [FrameSize]byte {
	var buf [FrameSize]byte
	buf[0] = f.Kind
	binary.LittleEndian.PutUint16(buf[2:4], f.Type)
	binary.LittleEndian.PutUint16(buf[4:6], f.Code)
	binary.LittleEndian.PutUint32(buf[8:12], uint32(f.Value))
	return buf
}

func DecodeFrame(buf [FrameSize]byte) Frame {
	return Frame{
		Kind:  buf[0],
		Type:  binary.LittleEndian.Uint16(buf[2:4]),
		Code:  binary.LittleEndian.Uint16(buf[4:6]),
		Value: int32(binary.LittleEndian.Uint32(buf[8:12])),
	}
}

func ReadFrame(r io.Reader) (Frame, error) {
	var buf [FrameSize]byte
	if _, err := io.ReadFull(r, buf[:]); err != nil {
		return Frame{}, err
	}
	return DecodeFrame(buf), nil
}
