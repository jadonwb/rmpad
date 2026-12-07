//go:build linux

package main

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os/exec"
	"strconv"
	"strings"
)

// TargetSpec describes where stylus input should be mapped on the desktop.
type TargetSpec struct {
	Kind  string `json:"kind"`  // "desktop", "monitor", "window", "region"
	Value string `json:"value"` // "", monitor name, window address/query, or "X,Y,W,H"
	Label string `json:"label"` // Human-readable summary
}

var errPickCancelled = errors.New("selection cancelled")

// parseRegion accepts "X,Y,W,H", slurp's "X,Y WxH", or "WxH+X+Y".
func parseRegion(s string) (rect, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return rect{}, fmt.Errorf("empty region")
	}

	// Format 1: "X,Y WxH" (slurp / omarchy-capture-region)
	if parts := strings.Fields(s); len(parts) == 2 {
		xy := strings.Split(parts[0], ",")
		wh := strings.Split(strings.ToLower(parts[1]), "x")
		if len(xy) == 2 && len(wh) == 2 {
			x, err1 := strconv.Atoi(xy[0])
			y, err2 := strconv.Atoi(xy[1])
			w, err3 := strconv.Atoi(wh[0])
			h, err4 := strconv.Atoi(wh[1])
			if err1 == nil && err2 == nil && err3 == nil && err4 == nil && w > 0 && h > 0 {
				return rect{X: x, Y: y, W: w, H: h}, nil
			}
		}
	}

	// Format 2: "X,Y,W,H"
	if parts := strings.Split(s, ","); len(parts) == 4 {
		x, err1 := strconv.Atoi(strings.TrimSpace(parts[0]))
		y, err2 := strconv.Atoi(strings.TrimSpace(parts[1]))
		w, err3 := strconv.Atoi(strings.TrimSpace(parts[2]))
		h, err4 := strconv.Atoi(strings.TrimSpace(parts[3]))
		if err1 == nil && err2 == nil && err3 == nil && err4 == nil && w > 0 && h > 0 {
			return rect{X: x, Y: y, W: w, H: h}, nil
		}
	}

	// Format 3: "WxH+X+Y"
	if idx := strings.IndexByte(s, '+'); idx > 0 {
		wh := strings.Split(strings.ToLower(s[:idx]), "x")
		rest := strings.Split(s[idx+1:], "+")
		if len(wh) == 2 && len(rest) == 2 {
			w, err1 := strconv.Atoi(wh[0])
			h, err2 := strconv.Atoi(wh[1])
			x, err3 := strconv.Atoi(rest[0])
			y, err4 := strconv.Atoi(rest[1])
			if err1 == nil && err2 == nil && err3 == nil && err4 == nil && w > 0 && h > 0 {
				return rect{X: x, Y: y, W: w, H: h}, nil
			}
		}
	}

	return rect{}, fmt.Errorf("invalid region %q (expected X,Y,W,H or \"X,Y WxH\")", s)
}

func formatRegionValue(r rect) string {
	return fmt.Sprintf("%d,%d,%d,%d", r.X, r.Y, r.W, r.H)
}

func rectClose(a, b rect, tol int) bool {
	return int(math.Abs(float64(a.X-b.X))) <= tol &&
		int(math.Abs(float64(a.Y-b.Y))) <= tol &&
		int(math.Abs(float64(a.W-b.W))) <= tol &&
		int(math.Abs(float64(a.H-b.H))) <= tol
}

func windowDisplayLabel(c hyprClient) string {
	title := strings.TrimSpace(c.Title)
	cls := strings.TrimSpace(c.Class)
	if title != "" && cls != "" && !strings.EqualFold(title, cls) {
		return fmt.Sprintf("%s (%s)", title, cls)
	}
	if title != "" {
		return title
	}
	if cls != "" {
		return cls
	}
	return c.Address
}

// resolvePickedGeometry matches a slurp / omarchy-capture-region selection
// against visible Hyprland windows and monitors so single-clicking a window
// locks dynamically to that window (tracking moves/resizes/scrolling).
func resolvePickedGeometry(raw string, mons []hyprMonitor, clients []hyprClient) (TargetSpec, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return TargetSpec{}, errPickCancelled
	}
	if strings.HasPrefix(raw, "monitor:") {
		name := strings.TrimSpace(strings.TrimPrefix(raw, "monitor:"))
		return TargetSpec{
			Kind:  "monitor",
			Value: name,
			Label: "Monitor " + name,
		}, nil
	}

	picked, err := parseRegion(raw)
	if err != nil {
		return TargetSpec{}, err
	}

	activeWSRect := make(map[int]rect, len(mons))
	for _, mon := range mons {
		activeWSRect[mon.ActiveWorkspace.ID] = monitorLogicalRect(mon)
	}

	// Prefer an exact/near match on a visible Hyprland window so window tracking
	// follows moves, resizes, and scrolling layouts.
	for _, c := range clients {
		if !c.Mapped || c.Hidden || c.Size[0] <= 0 || c.Size[1] <= 0 {
			continue
		}
		monRect, onActive := activeWSRect[c.Workspace.ID]
		if !onActive {
			continue
		}
		winRect := rect{X: c.At[0], Y: c.At[1], W: c.Size[0], H: c.Size[1]}
		visRect := intersectRect(winRect, monRect)
		if rectClose(picked, winRect, 4) || (visRect.W > 0 && rectClose(picked, visRect, 4)) {
			return TargetSpec{
				Kind:  "window",
				Value: c.Address,
				Label: windowDisplayLabel(c),
			}, nil
		}
	}

	// Check if it matches an entire monitor.
	for _, mon := range mons {
		if rectClose(picked, monitorLogicalRect(mon), 4) {
			return TargetSpec{
				Kind:  "monitor",
				Value: mon.Name,
				Label: "Monitor " + mon.Name,
			}, nil
		}
	}

	return TargetSpec{
		Kind:  "region",
		Value: formatRegionValue(picked),
		Label: fmt.Sprintf("Region %dx%d @ %d,%d", picked.W, picked.H, picked.X, picked.Y),
	}, nil
}

// pickTarget opens an interactive Wayland/Hyprland overlay picker:
//   - On Omarchy, runs `omarchy-capture-region smart --match-monitor` (drag a
//     region, or single-click any window or monitor to snap).
//   - Elsewhere on Hyprland, invokes `slurp` directly with monitor and visible
//     window rectangles hinted on stdin.
func pickTarget() (TargetSpec, error) {
	mons, _ := queryHyprMonitors()
	clients, _ := queryHyprClients()

	if path, err := exec.LookPath("omarchy-capture-region"); err == nil {
		out, err := exec.Command(path, "smart", "--match-monitor").Output()
		if err != nil {
			var exitErr *exec.ExitError
			if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
				return TargetSpec{}, errPickCancelled
			}
			return TargetSpec{}, fmt.Errorf("omarchy-capture-region: %w", err)
		}
		return resolvePickedGeometry(strings.TrimSpace(string(out)), mons, clients)
	}

	slurpPath, err := exec.LookPath("slurp")
	if err != nil {
		return TargetSpec{}, fmt.Errorf("neither omarchy-capture-region nor slurp is installed")
	}

	var hints strings.Builder
	activeWS := make(map[int]rect, len(mons))
	for _, mon := range mons {
		r := monitorLogicalRect(mon)
		activeWS[mon.ActiveWorkspace.ID] = r
		fmt.Fprintf(&hints, "%d,%d %dx%d\n", r.X, r.Y, r.W, r.H)
	}
	for _, c := range clients {
		if !c.Mapped || c.Hidden || c.Size[0] <= 0 || c.Size[1] <= 0 {
			continue
		}
		monRect, ok := activeWS[c.Workspace.ID]
		if !ok {
			continue
		}
		vis := intersectRect(rect{X: c.At[0], Y: c.At[1], W: c.Size[0], H: c.Size[1]}, monRect)
		if vis.W >= 32 && vis.H >= 32 {
			fmt.Fprintf(&hints, "%d,%d %dx%d\n", vis.X, vis.Y, vis.W, vis.H)
		}
	}

	cmd := exec.Command(slurpPath, "-d")
	if hints.Len() > 0 {
		cmd.Stdin = bytes.NewBufferString(hints.String())
	}
	out, err := cmd.Output()
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 {
			return TargetSpec{}, errPickCancelled
		}
		return TargetSpec{}, fmt.Errorf("slurp: %w", err)
	}
	return resolvePickedGeometry(strings.TrimSpace(string(out)), mons, clients)
}
