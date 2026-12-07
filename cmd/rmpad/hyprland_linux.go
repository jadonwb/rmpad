//go:build linux

package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"log"
	"math"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type rect struct {
	X int
	Y int
	W int
	H int
}

type insets struct {
	Top    int
	Right  int
	Bottom int
	Left   int
}

func parseInsets(s string) (insets, error) {
	if strings.TrimSpace(s) == "" {
		return insets{}, nil
	}
	parts := strings.Split(s, ",")
	if len(parts) != 4 {
		return insets{}, fmt.Errorf("inset must be top,right,bottom,left (got %q)", s)
	}
	vals := make([]int, 4)
	for i, p := range parts {
		v, err := strconv.Atoi(strings.TrimSpace(p))
		if err != nil || v < 0 {
			return insets{}, fmt.Errorf("invalid inset value %q", p)
		}
		vals[i] = v
	}
	return insets{Top: vals[0], Right: vals[1], Bottom: vals[2], Left: vals[3]}, nil
}

func applyInsets(r rect, in insets) rect {
	w := r.W - in.Left - in.Right
	h := r.H - in.Top - in.Bottom
	if w < 16 {
		w = r.W
		in.Left = 0
	}
	if h < 16 {
		h = r.H
		in.Top = 0
	}
	return rect{X: r.X + in.Left, Y: r.Y + in.Top, W: w, H: h}
}

func intersectRect(a, b rect) rect {
	x0 := max(a.X, b.X)
	y0 := max(a.Y, b.Y)
	x1 := min(a.X+a.W, b.X+b.W)
	y1 := min(a.Y+a.H, b.Y+b.H)
	if x1 <= x0 || y1 <= y0 {
		return rect{}
	}
	return rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
}

// fitAspect fits a tablet of aspect ratio (width/height) centered inside bounds,
// unless stretch is true in which case bounds is returned unchanged.
func fitAspect(bounds rect, aspect float64, stretch bool) rect {
	if stretch || aspect <= 0 || bounds.W <= 0 || bounds.H <= 0 {
		return bounds
	}
	boxAspect := float64(bounds.W) / float64(bounds.H)
	if boxAspect > aspect {
		// Box is wider than tablet: fit height, center horizontally
		w := int(math.Round(float64(bounds.H) * aspect))
		return rect{
			X: bounds.X + (bounds.W-w)/2,
			Y: bounds.Y,
			W: w,
			H: bounds.H,
		}
	}
	// Box is taller than tablet: fit width, center vertically
	h := int(math.Round(float64(bounds.W) / aspect))
	return rect{
		X: bounds.X,
		Y: bounds.Y + (bounds.H-h)/2,
		W: bounds.W,
		H: h,
	}
}

type hyprClient struct {
	Address      string `json:"address"`
	At           [2]int `json:"at"`
	Size         [2]int `json:"size"`
	Class        string `json:"class"`
	InitialClass string `json:"initialClass"`
	Title        string `json:"title"`
	Mapped       bool   `json:"mapped"`
	Hidden       bool   `json:"hidden"`
	Workspace    struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"workspace"`
}

type hyprMonitor struct {
	Name            string  `json:"name"`
	X               int     `json:"x"`
	Y               int     `json:"y"`
	Width           int     `json:"width"`
	Height          int     `json:"height"`
	Scale           float64 `json:"scale"`
	Focused         bool    `json:"focused"`
	ActiveWorkspace struct {
		ID int `json:"id"`
	} `json:"activeWorkspace"`
}

type hyprDevices struct {
	Tablets []struct {
		Name string `json:"name"`
	} `json:"tablets"`
}

func hyprlandAvailable() bool {
	return os.Getenv("HYPRLAND_INSTANCE_SIGNATURE") != ""
}

func listHyprWindows() error {
	out, err := exec.Command("hyprctl", "clients", "-j").Output()
	if err != nil {
		return fmt.Errorf("hyprctl clients -j: %w", err)
	}
	var clients []hyprClient
	if err := json.Unmarshal(out, &clients); err != nil {
		return err
	}
	for _, c := range clients {
		if !c.Mapped {
			continue
		}
		fmt.Printf("%-14s  ws=%-3d  %4dx%-4d @ %4d,%-4d  class=%-18s  title=%q\n",
			c.Address, c.Workspace.ID, c.Size[0], c.Size[1], c.At[0], c.At[1], c.Class, c.Title)
	}
	return nil
}

type hyprMapper struct {
	deviceName  string
	windowQuery string
	monitorName string
	inset       insets
	stretch     bool
	verbose     bool

	mu            sync.Mutex
	aspect        float64
	lastApplied   rect
	hasApplied    bool
	targetVisible atomic.Bool
	syncSeq       atomic.Uint64
	stopCh        chan struct{}
	stopOnce      sync.Once
}

func newHyprMapper(windowQuery, monitorName string, in insets, stretch, verbose bool) *hyprMapper {
	if !hyprlandAvailable() {
		return nil
	}
	m := &hyprMapper{
		windowQuery: windowQuery,
		monitorName: monitorName,
		inset:       in,
		stretch:     stretch,
		verbose:     verbose,
		stopCh:      make(chan struct{}),
	}
	// Monitor mode is always visible; window mode starts false until verified visible.
	m.targetVisible.Store(windowQuery == "")
	return m
}

// IsTargetVisible reports whether the locked window is currently on an active
// workspace and visible on screen (always true in monitor mode).
func (m *hyprMapper) IsTargetVisible() bool {
	if m == nil {
		return true
	}
	return m.targetVisible.Load()
}

func (m *hyprMapper) Start(initialAspect float64) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.aspect = initialAspect
	m.mu.Unlock()

	// Wait briefly for Hyprland/libinput to register the new uinput tablet.
	m.deviceName = discoverHyprTabletName("remarkable", 1500*time.Millisecond)
	if m.deviceName == "" {
		m.deviceName = "remarkable-pad"
	}
	log.Printf("hyprland tablet device: %s", m.deviceName)

	m.Sync()
	go m.watchEvents()
}

func (m *hyprMapper) SetAspect(aspect float64) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.aspect = aspect
	m.mu.Unlock()
	m.Sync()
}

func (m *hyprMapper) Sync() {
	if m == nil {
		return
	}
	m.mu.Lock()
	aspect := m.aspect
	m.mu.Unlock()

	bounds, label, ok := m.resolveTargetBounds()
	if !ok {
		if m.windowQuery != "" && m.targetVisible.Swap(false) {
			log.Printf("locked window %q not currently visible on screen; pausing pen input", m.windowQuery)
		}
		return
	}
	if m.windowQuery != "" && !m.targetVisible.Swap(true) {
		log.Printf("locked window visible: %s", label)
	}
	mapped := fitAspect(applyInsets(bounds, m.inset), aspect, m.stretch)

	m.mu.Lock()
	same := m.hasApplied && m.lastApplied == mapped
	if !same {
		m.lastApplied = mapped
		m.hasApplied = true
	}
	m.mu.Unlock()

	if same {
		return
	}

	if err := m.applyHyprRegion(mapped); err != nil {
		log.Printf("hyprctl region update failed: %v", err)
		return
	}
	log.Printf("mapped pad -> %s (%dx%d @ %d,%d)", label, mapped.W, mapped.H, mapped.X, mapped.Y)
}

func (m *hyprMapper) applyHyprRegion(r rect) error {
	// Hyprland 0.57+ Lua config uses `hyprctl eval 'hl.device(...)'`
	lua := fmt.Sprintf(
		"hl.device({ name = %q, output = \"\", absolute_region_position = true, region_position = { %d, %d }, region_size = { %d, %d } })",
		m.deviceName, r.X, r.Y, r.W, r.H,
	)
	out, err := exec.Command("hyprctl", "eval", lua).CombinedOutput()
	outStr := strings.TrimSpace(string(out))
	if err == nil && strings.HasPrefix(outStr, "ok") {
		return nil
	}

	// Fallback for classic Hyprland (< 0.57) using `hyprctl --batch keyword ...`
	batch := fmt.Sprintf(
		"keyword device[%s]:absolute_region_position true ; keyword device[%s]:region_position %d %d ; keyword device[%s]:region_size %d %d",
		m.deviceName, m.deviceName, r.X, r.Y, m.deviceName, r.W, r.H,
	)
	out2, err2 := exec.Command("hyprctl", "--batch", batch).CombinedOutput()
	out2Str := strings.TrimSpace(string(out2))
	if err2 == nil && strings.HasPrefix(out2Str, "ok") {
		return nil
	}
	return fmt.Errorf("eval=%q (%v), keyword=%q (%v)", outStr, err, out2Str, err2)
}

func (m *hyprMapper) Close() {
	if m == nil {
		return
	}
	m.stopOnce.Do(func() {
		close(m.stopCh)
		if m.deviceName != "" && m.hasApplied {
			// Classic Hyprland fallback reset (on Lua Hyprland the per-device entry
			// applies only to this virtual tablet which is destroyed on exit).
			batch := fmt.Sprintf(
				"keyword device[%s]:region_position 0 0 ; keyword device[%s]:region_size 0 0",
				m.deviceName, m.deviceName,
			)
			_ = exec.Command("hyprctl", "--batch", batch).Run()
		}
	})
}

func (m *hyprMapper) scheduleSync() {
	seq := m.syncSeq.Add(1)
	go func() {
		// Re-sync after short, medium, and settled delays so Hyprland scrolling
		// and tiling animations have finished moving the target window.
		for _, delay := range []time.Duration{50 * time.Millisecond, 180 * time.Millisecond, 250 * time.Millisecond} {
			select {
			case <-m.stopCh:
				return
			case <-time.After(delay):
			}
			if m.syncSeq.Load() != seq {
				return
			}
			m.Sync()
		}
	}()
}

func (m *hyprMapper) watchEvents() {
	sig := os.Getenv("HYPRLAND_INSTANCE_SIGNATURE")
	xdg := os.Getenv("XDG_RUNTIME_DIR")
	sockPath := filepath.Join(xdg, "hypr", sig, ".socket2.sock")
	conn, err := net.Dial("unix", sockPath)
	if err != nil {
		return
	}
	go func() {
		<-m.stopCh
		_ = conn.Close()
	}()

	scanner := bufio.NewScanner(conn)
	for scanner.Scan() {
		line := scanner.Text()
		event, _, _ := strings.Cut(line, ">>")
		switch event {
		case "activewindow", "activewindowv2",
			"movewindow", "movewindowv2", "openwindow", "closewindow",
			"windowtitle", "windowtitlev2", "fullscreen", "changefloatingmode",
			"workspace", "workspacev2", "focusedmon", "monitoradded", "monitorremoved":
			m.scheduleSync()
		}
	}
}

func discoverHyprTabletName(substr string, timeout time.Duration) string {
	deadline := time.Now().Add(timeout)
	needle := strings.ToLower(substr)
	for time.Now().Before(deadline) {
		out, err := exec.Command("hyprctl", "devices", "-j").Output()
		if err == nil {
			var devs hyprDevices
			if json.Unmarshal(out, &devs) == nil {
				for _, tab := range devs.Tablets {
					if strings.Contains(strings.ToLower(tab.Name), needle) {
						return tab.Name
					}
				}
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	return ""
}

func monitorLogicalRect(mon hyprMonitor) rect {
	scale := mon.Scale
	if scale <= 0 {
		scale = 1.0
	}
	return rect{
		X: mon.X,
		Y: mon.Y,
		W: int(math.Round(float64(mon.Width) / scale)),
		H: int(math.Round(float64(mon.Height) / scale)),
	}
}

func queryHyprMonitors() ([]hyprMonitor, error) {
	out, err := exec.Command("hyprctl", "monitors", "-j").Output()
	if err != nil {
		return nil, err
	}
	var mons []hyprMonitor
	if err := json.Unmarshal(out, &mons); err != nil {
		return nil, err
	}
	return mons, nil
}

func (m *hyprMapper) resolveTargetBounds() (rect, string, bool) {
	mons, err := queryHyprMonitors()
	if err != nil {
		return rect{}, "", false
	}

	if m.windowQuery != "" {
		out, err := exec.Command("hyprctl", "clients", "-j").Output()
		if err != nil {
			return rect{}, "", false
		}
		var clients []hyprClient
		if err := json.Unmarshal(out, &clients); err != nil {
			return rect{}, "", false
		}

		// Map active workspace ID -> visible monitor logical rect
		activeWSRect := make(map[int]rect, len(mons))
		for _, mon := range mons {
			activeWSRect[mon.ActiveWorkspace.ID] = monitorLogicalRect(mon)
		}

		q := strings.ToLower(m.windowQuery)
		var best *hyprClient
		var bestVis rect
		for i := range clients {
			c := &clients[i]
			if !c.Mapped || c.Hidden || c.Size[0] <= 0 || c.Size[1] <= 0 {
				continue
			}
			matches := strings.ToLower(c.Address) == q ||
				strings.Contains(strings.ToLower(c.Class), q) ||
				strings.Contains(strings.ToLower(c.InitialClass), q) ||
				strings.Contains(strings.ToLower(c.Title), q)
			if !matches {
				continue
			}
			monRect, onActiveWS := activeWSRect[c.Workspace.ID]
			if !onActiveWS {
				continue
			}
			winRect := rect{X: c.At[0], Y: c.At[1], W: c.Size[0], H: c.Size[1]}
			vis := intersectRect(winRect, monRect)
			// Require meaningful on-screen visibility (skip windows scrolled off-screen)
			if vis.W < 64 || vis.H < 64 {
				continue
			}
			if best == nil || vis.W*vis.H > bestVis.W*bestVis.H {
				best = c
				bestVis = vis
			}
		}
		if best == nil {
			return rect{}, "", false
		}
		label := fmt.Sprintf("window %s (%s)", best.Class, best.Title)
		return bestVis, label, true
	}

	// Monitor mapping (named or focused monitor)
	var mon *hyprMonitor
	for i := range mons {
		if m.monitorName != "" {
			if strings.EqualFold(mons[i].Name, m.monitorName) {
				mon = &mons[i]
				break
			}
		} else if mons[i].Focused {
			mon = &mons[i]
			break
		}
	}
	if mon == nil && len(mons) > 0 {
		mon = &mons[0]
	}
	if mon == nil {
		return rect{}, "", false
	}
	return monitorLogicalRect(*mon), "monitor " + mon.Name, true
}
