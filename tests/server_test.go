package tests

import (
	"bufio"
	"errors"
	"fmt"
	"github.com/IfenaikeElias/Valleta/server"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func TestListenforConnAndAcceptConn(t *testing.T) {
	s := &server.Server{}
	s.ListenforConn("127.0.0.1:0")
	defer s.CloseConn()
	if s.Listener == nil {
		t.Fatal("Listener not set")
	}

	go func() {
		c, err := net.Dial("tcp", s.Listener.Addr().String())
		if err == nil {
			c.Close()
		}
	}()
	conn, err := s.AcceptConn()
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

func TestCloseConn(t *testing.T) {
	s := &server.Server{}
	s.ListenforConn("127.0.0.1:0")
	s.CloseConn()
	if _, err := s.AcceptConn(); err == nil {
		t.Fatal("Accept should fail after CloseConn")
	}
	(&server.Server{}).CloseConn() // nil listener must not panic
}

// ListenforConn exits the process on bind failure, so run it in a child.
func TestListenforConn_ExitsWhenAddressInUse(t *testing.T) {
	if addr := os.Getenv("VALLETA_LISTEN_ADDR"); addr != "" {
		(&server.Server{}).ListenforConn(addr)
		os.Exit(0)
	}

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	cmd := exec.Command(os.Args[0], "-test.run=^TestListenforConn_ExitsWhenAddressInUse$")
	cmd.Env = append(os.Environ(), "VALLETA_LISTEN_ADDR="+ln.Addr().String())
	out, err := cmd.CombinedOutput()

	var ee *exec.ExitError
	if !errors.As(err, &ee) || ee.ExitCode() != 1 {
		t.Fatalf("expected exit code 1, got %v\n%s", err, out)
	}
	if !strings.Contains(string(out), "server: failed to bind") {
		t.Fatalf("missing error message:\n%s", out)
	}
}

// Serve must stop once the listener is closed instead of spinning on
// Accept errors forever.
func TestServe_ReturnsAfterCloseConn(t *testing.T) {
	s := &server.Server{Router: server.Routes}
	s.ListenforConn("127.0.0.1:0")
	done := make(chan struct{})
	go func() {
		s.Serve()
		close(done)
	}()
	s.CloseConn()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Serve did not return after CloseConn")
	}
}

// Start is the one-call entry point for library users: it must bind the
// address it is given and serve real requests on it.
func TestStart_ListensAndServes(t *testing.T) {
	// reserve a free port, then hand it to Start
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	s := &server.Server{Router: server.Routes}
	go s.Start(addr)

	// Start binds in the background, so retry until it accepts
	var c net.Conn
	deadline := time.Now().Add(2 * time.Second)
	for {
		if c, err = net.Dial("tcp", addr); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Start never listened on %s: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))

	fmt.Fprint(c, "GET /echo/started HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	r := readResponse(t, bufio.NewReader(c))
	if r.StatusCode != 200 || r.Text != "started" {
		t.Fatalf("got %d %q, want 200 \"started\"", r.StatusCode, r.Text)
	}
}
