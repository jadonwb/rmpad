//go:build linux

package main

import (
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"os/signal"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"

	"github.com/jadonwb/rmpad/internal/protocol"
)

type tabletServer struct {
	pen         *penDevice
	appload     *appLoadConn
	listenAddr  string
	orientation atomic.Uint32

	clientMu   sync.Mutex
	client     net.Conn
	statusText string
}

func (s *tabletServer) currentOrientation() protocol.Orientation {
	return protocol.Orientation(s.orientation.Load())
}

func (s *tabletServer) setStatus(status string) {
	s.clientMu.Lock()
	s.statusText = status
	s.clientMu.Unlock()
	_ = s.appload.Send(appMsgStatus, status)
}

func (s *tabletServer) sendStateToUI() {
	s.clientMu.Lock()
	status := s.statusText
	s.clientMu.Unlock()
	_ = s.appload.Send(appMsgStatus, status)
	_ = s.appload.Send(appMsgOrientation, s.currentOrientation().String())
	_ = s.appload.Send(appMsgListenAddr, s.listenAddr)
}

func (s *tabletServer) setOrientation(o protocol.Orientation) {
	s.orientation.Store(uint32(o))
	_ = s.appload.Send(appMsgOrientation, o.String())

	s.clientMu.Lock()
	c := s.client
	s.clientMu.Unlock()
	if c != nil {
		raw := protocol.EncodeFrame(protocol.Frame{
			Kind:  protocol.MsgOrientation,
			Value: int32(o),
		})
		if _, err := c.Write(raw[:]); err != nil {
			s.dropClient(c)
		}
	}
}

func (s *tabletServer) setClient(c net.Conn) {
	if tc, ok := c.(*net.TCPConn); ok {
		_ = tc.SetNoDelay(true)
	}
	h := s.pen.handshake
	h.Orientation = s.currentOrientation()
	raw := h.Encode()
	if _, err := c.Write(raw[:]); err != nil {
		_ = c.Close()
		return
	}

	s.clientMu.Lock()
	old := s.client
	s.client = c
	s.clientMu.Unlock()
	if old != nil {
		_ = old.Close()
	}

	peer := c.RemoteAddr().String()
	log.Printf("desktop connected: %s", peer)
	s.setStatus("connected:" + peer)

	// Watch for client disconnect even when stylus is idle.
	go func(conn net.Conn) {
		var tmp [1]byte
		_, _ = conn.Read(tmp[:])
		s.dropClient(conn)
	}(c)
}

func (s *tabletServer) dropClient(c net.Conn) {
	s.clientMu.Lock()
	if s.client != c {
		s.clientMu.Unlock()
		return
	}
	s.client = nil
	s.clientMu.Unlock()
	_ = c.Close()
	log.Printf("desktop disconnected")
	s.setStatus("waiting")
}

func (s *tabletServer) streamPenLoop(done <-chan struct{}) {
	readBuf := make([]byte, s.pen.evSize*64)
	batch := make([]byte, 0, protocol.FrameSize*64)

	flush := func() {
		if len(batch) == 0 {
			return
		}
		s.clientMu.Lock()
		c := s.client
		s.clientMu.Unlock()
		if c != nil {
			if _, err := c.Write(batch); err != nil {
				s.dropClient(c)
			}
		}
		batch = batch[:0]
	}

	for {
		select {
		case <-done:
			return
		default:
		}
		err := s.pen.readEvents(readBuf, func(evType, code uint16, value int32) {
			raw := protocol.EncodeFrame(protocol.Frame{
				Kind:  protocol.MsgInputEvent,
				Type:  evType,
				Code:  code,
				Value: value,
			})
			batch = append(batch, raw[:]...)
			// Flush immediately on EV_SYN / SYN_REPORT for minimal stylus latency
			if evType == 0 && code == 0 {
				flush()
			}
		})
		flush()
		if err != nil {
			select {
			case <-done:
				return
			default:
				log.Printf("evdev read ended: %v", err)
				return
			}
		}
	}
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func main() {
	// AppLoad invokes backend/entry with argv[1] = unix socket path (no flags).
	var appLoadSocket string
	if len(os.Args) >= 2 && !strings.HasPrefix(os.Args[1], "-") {
		appLoadSocket = os.Args[1]
	}

	fs := flag.NewFlagSet("rmpad-tablet", flag.ExitOnError)
	listenFlag := fs.String("listen", getenv("RMPAD_LISTEN", fmt.Sprintf("127.0.0.1:%d", protocol.DefaultPort)), "TCP listen address (e.g. 127.0.0.1:2002 or 0.0.0.0:2002)")
	devFlag := fs.String("device", "", "Evdev stylus path (auto-detected when empty)")
	orientFlag := fs.String("orientation", getenv("RMPAD_ORIENTATION", "portrait"), "Initial orientation (portrait, landscape, landscape-ccw)")
	if appLoadSocket == "" {
		_ = fs.Parse(os.Args[1:])
	}

	var al *appLoadConn
	if appLoadSocket != "" {
		var err error
		al, err = dialAppLoad(appLoadSocket)
		if err != nil {
			log.Fatalf("appload dial failed: %v", err)
		}
		defer al.Close()
	}

	devPath := *devFlag
	if devPath == "" {
		devPath = detectPenDevice()
	}
	pen, err := openPenDevice(devPath)
	if err != nil {
		_ = al.Send(appMsgStatus, "error:"+err.Error())
		log.Fatalf("failed to open pen device %s: %v", devPath, err)
	}
	defer pen.Close()

	ln, err := net.Listen("tcp", *listenFlag)
	if err != nil {
		_ = al.Send(appMsgStatus, "error:"+err.Error())
		log.Fatalf("listen %s: %v", *listenFlag, err)
	}
	defer ln.Close()

	listeners := []net.Listener{ln}
	listenSummary := *listenFlag
	// When using the default loopback listener, also bind the point-to-point
	// USB gadget IP (10.11.99.1) so wired Direct TCP works out of the box with
	// zero Wi-Fi/LAN exposure.
	defaultLoopback := fmt.Sprintf("127.0.0.1:%d", protocol.DefaultPort)
	if *listenFlag == defaultLoopback {
		usbAddr := fmt.Sprintf("10.11.99.1:%d", protocol.DefaultPort)
		if usbLn, uerr := net.Listen("tcp", usbAddr); uerr == nil {
			defer usbLn.Close()
			listeners = append(listeners, usbLn)
			listenSummary = *listenFlag + " / " + usbAddr
		}
	}

	initOrient, err := protocol.ParseOrientation(*orientFlag)
	if err != nil {
		initOrient = protocol.OrientationPortrait
	}

	srv := &tabletServer{
		pen:        pen,
		appload:    al,
		listenAddr: listenSummary,
		statusText: "waiting",
	}
	srv.orientation.Store(uint32(initOrient))
	srv.sendStateToUI()

	log.Printf("rmpad-tablet grabbing %s (%dx%d) listening on %s", pen.path, pen.handshake.MaxX, pen.handshake.MaxY, listenSummary)

	done := make(chan struct{})
	var closeOnce sync.Once
	shutdown := func() {
		closeOnce.Do(func() {
			close(done)
			for _, l := range listeners {
				_ = l.Close()
			}
			_ = pen.Close()
			srv.clientMu.Lock()
			if srv.client != nil {
				_ = srv.client.Close()
			}
			srv.clientMu.Unlock()
		})
	}

	// Signal handler for clean EVIOCGRAB release
	sigCh := make(chan os.Signal, 2)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigCh
		shutdown()
	}()

	go srv.streamPenLoop(done)

	for _, l := range listeners {
		go func(listener net.Listener) {
			for {
				conn, err := listener.Accept()
				if err != nil {
					return
				}
				srv.setClient(conn)
			}
		}(l)
	}

	if al != nil {
		for {
			mtype, payload, err := al.Recv()
			if err != nil {
				if err != io.EOF {
					log.Printf("appload recv: %v", err)
				}
				shutdown()
				return
			}
			switch mtype {
			case appMsgRequestState:
				srv.sendStateToUI()
			case appMsgSetOrientation:
				if o, err := protocol.ParseOrientation(strings.TrimSpace(payload)); err == nil {
					srv.setOrientation(o)
				}
			case appMsgSysTerminate:
				shutdown()
				return
			}
		}
	} else {
		<-done
	}
}
