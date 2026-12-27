package tests

import (
	"github.com/IfenaikeElias/Valleta/server"
	"errors"
	"net"
	"os"
	"os/exec"
	"strings"
	"testing"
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
	if !strings.Contains(string(out), "Failed to bind") {
		t.Fatalf("missing error message:\n%s", out)
	}
}
