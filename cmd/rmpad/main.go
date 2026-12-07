//go:build linux

package main

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/jadonwb/rmpad/internal/protocol"
	"github.com/jadonwb/rmpad/internal/transform"
)

func getenv(keys ...string) string {
	for _, k := range keys {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
	}
	return ""
}

func main() {
	log.SetFlags(log.Ltime)

	defaultHost := getenv("RMPAD_HOST", "RM_HOST")
	if defaultHost == "" {
		defaultHost = "root@10.11.99.1"
	}

	hostFlag := flag.String("host", defaultHost, "SSH target for tunneling to tablet Pad Mode (e.g. root@10.11.99.1 or root@remarkable)")
	tcpFlag := flag.String("tcp", getenv("RMPAD_TCP"), "Connect directly to tablet TCP address instead of SSH tunnel (e.g. 10.11.99.1:2002)")
	portFlag := flag.Int("port", protocol.DefaultPort, "Tablet Pad Mode TCP port (used with --host SSH tunnel)")
	windowFlag := flag.String("window", "", "Hyprland window class, title, or address to lock tablet input to (e.g. sketch)")
	monitorFlag := flag.String("monitor", "", "Hyprland monitor name to lock tablet input to (default: focused monitor)")
	orientFlag := flag.String("orientation", "auto", "Orientation: auto (follow tablet), portrait, landscape, landscape-ccw, portrait-flipped")
	stretchFlag := flag.Bool("stretch", false, "Stretch tablet area to fill window/monitor instead of preserving aspect ratio")
	insetFlag := flag.String("inset", "", "Optional top,right,bottom,left pixel inset inside locked window")
	listWinFlag := flag.Bool("list-windows", false, "List open Hyprland windows and exit")
	verboseFlag := flag.Bool("verbose", false, "Log individual stylus events")
	flag.Parse()

	if *listWinFlag {
		if err := listHyprWindows(); err != nil {
			log.Fatal(err)
		}
		return
	}

	in, err := parseInsets(*insetFlag)
	if err != nil {
		log.Fatal(err)
	}

	overrideOrient := false
	var forcedOrient protocol.Orientation
	if *orientFlag != "auto" {
		forcedOrient, err = protocol.ParseOrientation(*orientFlag)
		if err != nil {
			log.Fatal(err)
		}
		overrideOrient = true
	}

	// Open SSH tunnel once if using SSH transport
	targetAddr := strings.TrimSpace(*tcpFlag)
	var tun *tunnel
	if targetAddr == "" {
		log.Printf("opening SSH tunnel to %s (port %d)...", *hostFlag, *portFlag)
		tun, err = startSSHTunnel(*hostFlag, *portFlag)
		if err != nil {
			log.Fatal(err)
		}
		defer tun.Close()
		targetAddr = tun.addr
	}

	// Create virtual uinput graphics tablet
	initHandshake := protocol.Handshake{
		MaxX:        11180,
		MaxY:        15340,
		MaxPressure: 4096,
		MaxDistance: 65535,
		TiltMin:     -9000,
		TiltMax:     9000,
	}
	tablet, err := openUInputTablet("reMarkable Pad", initHandshake)
	if err != nil {
		log.Fatal(err)
	}
	defer tablet.Close()

	mapper := newHyprMapper(*windowFlag, *monitorFlag, in, *stretchFlag, *verboseFlag)
	defer mapper.Close()

	geom := transform.Geometry{MaxX: initHandshake.MaxX, MaxY: initHandshake.MaxY}
	activeOrient := protocol.OrientationPortrait
	if overrideOrient {
		activeOrient = forcedOrient
	}
	mapper.Start(geom.AspectRatio(activeOrient))

	stopCh := make(chan struct{})
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)

	var (
		connMu     sync.Mutex
		activeConn net.Conn
	)
	setActiveConn := func(c net.Conn) {
		connMu.Lock()
		activeConn = c
		connMu.Unlock()
	}
	go func() {
		<-sigCh
		close(stopCh)
		connMu.Lock()
		c := activeConn
		connMu.Unlock()
		if c != nil {
			_ = c.Close()
		}
	}()

	log.Printf("rmpad ready (target=%s, orientation=%s). Open 'Pad Mode' on your tablet. Press Ctrl+C to quit.", targetAddr, *orientFlag)

	waitingLogged := false
	for {
		select {
		case <-stopCh:
			return
		default:
		}

		conn, err := net.DialTimeout("tcp", targetAddr, 2*time.Second)
		if err != nil {
			if !waitingLogged {
				log.Printf("waiting for Pad Mode on tablet...")
				waitingLogged = true
			}
			select {
			case <-stopCh:
				return
			case <-time.After(1 * time.Second):
				continue
			}
		}

		if tc, ok := conn.(*net.TCPConn); ok {
			_ = tc.SetNoDelay(true)
		}
		setActiveConn(conn)

		hs, err := protocol.ReadHandshake(conn)
		if err != nil {
			_ = conn.Close()
			setActiveConn(nil)
			if !waitingLogged {
				log.Printf("waiting for Pad Mode on tablet...")
				waitingLogged = true
			}
			select {
			case <-stopCh:
				return
			case <-time.After(1 * time.Second):
				continue
			}
		}

		waitingLogged = false
		geom = transform.Geometry{MaxX: hs.MaxX, MaxY: hs.MaxY}
		if !overrideOrient {
			activeOrient = hs.Orientation
		}
		log.Printf("connected to tablet (%dx%d, orientation=%s)", geom.MaxX, geom.MaxY, activeOrient)
		mapper.SetAspect(geom.AspectRatio(activeOrient))

		wasSuppressed := false
		for {
			f, err := protocol.ReadFrame(conn)
			if err != nil {
				tablet.ReleaseAll()
				_ = conn.Close()
				setActiveConn(nil)
				if errors.Is(err, io.EOF) || strings.Contains(err.Error(), "closed") {
					select {
					case <-stopCh:
						return
					default:
						log.Printf("tablet disconnected; waiting for reconnect...")
					}
				}
				break
			}

			switch f.Kind {
			case protocol.MsgOrientation:
				if !overrideOrient {
					activeOrient = protocol.Orientation(f.Value)
					log.Printf("tablet orientation changed -> %s", activeOrient)
					mapper.SetAspect(geom.AspectRatio(activeOrient))
				}
			case protocol.MsgInputEvent:
				if !mapper.IsTargetVisible() {
					if !wasSuppressed {
						tablet.ReleaseAll()
						wasSuppressed = true
					}
					continue
				}
				wasSuppressed = false
				outType, outCode, outVal := transform.MapEvent(f.Type, f.Code, f.Value, geom, activeOrient)
				_ = tablet.Emit(outType, outCode, outVal)
				if *verboseFlag && outType != transform.EvSyn {
					fmt.Printf("ev type=%d code=%d val=%d\n", outType, outCode, outVal)
				}
			}
		}
	}
}
