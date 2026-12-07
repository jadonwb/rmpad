package transform

import "github.com/jadonwb/rmpad/internal/protocol"

const (
	EvSyn uint16 = 0x00
	EvKey uint16 = 0x01
	EvAbs uint16 = 0x03

	AbsX        uint16 = 0
	AbsY        uint16 = 1
	AbsPressure uint16 = 24
	AbsDistance uint16 = 25
	AbsTiltX    uint16 = 26
	AbsTiltY    uint16 = 27

	// Normalized uinput axis ceiling. Using a fixed normalized range lets us
	// rotate between portrait and landscape live without recreating /dev/uinput;
	// aspect ratio is preserved by mapping the Hyprland tablet region.
	NormalizedMax int32 = 65535
)

// Geometry holds the physical digitizer axis limits in upright portrait orientation.
type Geometry struct {
	MaxX int32
	MaxY int32
}

// AspectRatio returns width / height for the active orientation.
func (g Geometry) AspectRatio(o protocol.Orientation) float64 {
	if g.MaxX <= 0 || g.MaxY <= 0 {
		return 1.0
	}
	switch o {
	case protocol.OrientationLandscapeCW, protocol.OrientationLandscapeCCW:
		return float64(g.MaxY) / float64(g.MaxX)
	default:
		return float64(g.MaxX) / float64(g.MaxY)
	}
}

func clampNorm(v, max int32) int32 {
	if max <= 0 {
		return 0
	}
	if v < 0 {
		v = 0
	}
	if v > max {
		v = max
	}
	return int32((int64(v) * int64(NormalizedMax)) / int64(max))
}

// MapEvent transforms an incoming Linux input event from the tablet's native
// upright portrait coordinate system (verified on Paper Pro: 0,0 top-left,
// maxX,maxY bottom-right) into normalized 0..65535 uinput coordinates for o.
func MapEvent(evType, code uint16, value int32, g Geometry, o protocol.Orientation) (uint16, uint16, int32) {
	if evType != EvAbs {
		return evType, code, value
	}

	switch o {
	case protocol.OrientationPortrait:
		switch code {
		case AbsX:
			return EvAbs, AbsX, clampNorm(value, g.MaxX)
		case AbsY:
			return EvAbs, AbsY, clampNorm(value, g.MaxY)
		default:
			return evType, code, value
		}

	case protocol.OrientationLandscapeCW:
		// Tablet rotated 90° clockwise (USB-C & power button along top edge):
		// portrait bottom-left (0, MaxY) -> landscape top-left (0, 0)
		// portrait top-right (MaxX, 0) -> landscape bottom-right (MaxY, MaxX)
		switch code {
		case AbsX:
			return EvAbs, AbsY, clampNorm(value, g.MaxX)
		case AbsY:
			return EvAbs, AbsX, clampNorm(g.MaxY-value, g.MaxY)
		case AbsTiltX:
			return EvAbs, AbsTiltY, value
		case AbsTiltY:
			return EvAbs, AbsTiltX, -value
		default:
			return evType, code, value
		}

	case protocol.OrientationLandscapeCCW:
		// Tablet rotated 90° counter-clockwise (USB-C & power button along bottom edge):
		// portrait top-right (MaxX, 0) -> landscape top-left (0, 0)
		// portrait bottom-left (0, MaxY) -> landscape bottom-right (MaxY, MaxX)
		switch code {
		case AbsX:
			return EvAbs, AbsY, clampNorm(g.MaxX-value, g.MaxX)
		case AbsY:
			return EvAbs, AbsX, clampNorm(value, g.MaxY)
		case AbsTiltX:
			return EvAbs, AbsTiltY, -value
		case AbsTiltY:
			return EvAbs, AbsTiltX, value
		default:
			return evType, code, value
		}

	case protocol.OrientationPortraitFlipped:
		switch code {
		case AbsX:
			return EvAbs, AbsX, clampNorm(g.MaxX-value, g.MaxX)
		case AbsY:
			return EvAbs, AbsY, clampNorm(g.MaxY-value, g.MaxY)
		case AbsTiltX:
			return EvAbs, AbsTiltX, -value
		case AbsTiltY:
			return EvAbs, AbsTiltY, -value
		default:
			return evType, code, value
		}

	default:
		return evType, code, value
	}
}
