package tests

import (
	"bufio"
	"fmt"
	"github.com/IfenaikeElias/Valleta/server"
	"io"
	"net"
	"sync"
	"testing"
	"time"
)

// startServer runs the server's own accept loop (Serve, which Start uses)
// on a random local port and returns its address. Listening first lets the
// test learn the port before the blocking loop starts.
func startServer(t *testing.T) string {
	t.Helper()
	s := &server.Server{Router: server.Routes}
	s.ListenforConn("127.0.0.1:0")
	done := make(chan struct{})
	go func() {
		s.Serve()
		close(done)
	}()
	t.Cleanup(func() {
		s.CloseConn()
		<-done // Serve must return once the listener is closed
	})
	return s.Listener.Addr().String()
}

func dialServer(t *testing.T, addr string) (net.Conn, *bufio.Reader) {
	t.Helper()
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	t.Cleanup(func() { c.Close() })
	return c, bufio.NewReader(c)
}

func TestHandleConn_ServesRequest(t *testing.T) {
	c, br := dialServer(t, startServer(t))
	fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	r := readResponse(t, br)
	if r.StatusCode != 200 || r.Text != "Hey This is root" {
		t.Fatalf("got %d %q", r.StatusCode, r.Text)
	}
}

func TestHandleConn_ClosesWhenAsked(t *testing.T) {
	addr := startServer(t)
	for name, raw := range map[string]string{
		"HTTP/1.0 default":  "GET /echo/x HTTP/1.0\r\nHost: x\r\n\r\n",
		"Connection: close": "GET /echo/x HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n",
	} {
		c, br := dialServer(t, addr)
		fmt.Fprint(c, raw)
		readResponse(t, br)
		if _, err := br.ReadByte(); err != io.EOF {
			t.Errorf("%s: expected server to close, got %v", name, err)
		}
	}
}

func TestHandleConn_KeepAliveServesMultipleRequests(t *testing.T) {
	c, br := dialServer(t, startServer(t))
	for i := 0; i < 3; i++ {
		fmt.Fprintf(c, "GET /echo/%d HTTP/1.1\r\nhost: x\r\nconnection: keep-alive\r\n\r\n", i)
		r := readResponse(t, br)
		if r.Text != fmt.Sprint(i) {
			t.Fatalf("request %d: got %q", i, r.Text)
		}
	}
}

func TestHandleConn_ReturnsOnClientDisconnect(t *testing.T) {
	srv, client := tcpPair(t)
	done := make(chan struct{})
	go func() {
		(&server.Server{Router: server.Routes}).HandleConn(srv)
		close(done)
	}()
	client.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("HandleConn did not return after client hung up")
	}
}

func TestHandleConn_ConcurrentConnections(t *testing.T) {
	addr := startServer(t)
	var wg sync.WaitGroup
	errs := make(chan error, 50)
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			c, err := net.Dial("tcp", addr)
			if err != nil {
				errs <- err
				return
			}
			defer c.Close()
			c.SetDeadline(time.Now().Add(3 * time.Second))
			fmt.Fprintf(c, "GET /echo/c%d HTTP/1.1\r\nHost: x\r\n\r\n", i)
			r, err := readResponseErr(bufio.NewReader(c))
			if err != nil {
				errs <- err
			} else if r.Text != fmt.Sprintf("c%d", i) {
				errs <- fmt.Errorf("conn %d got %q", i, r.Text)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Error(err)
	}
}

func TestHandleConn_CustomIdleTimeout(t *testing.T) {
	srv, client := tcpPair(t)
	s := &server.Server{Router: server.Routes, IdleTimeout: 100 * time.Millisecond}
	go s.HandleConn(srv)

	client.SetReadDeadline(time.Now().Add(2 * time.Second))
	start := time.Now()
	if _, err := client.Read(make([]byte, 1)); err != io.EOF {
		t.Fatalf("expected server to close idle connection, got %v", err)
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("closed after %v, want ~100ms", took)
	}
}
