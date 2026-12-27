package tests

// Regression tests for the bugs found in review. Every TestBug* test here is
// expected to FAIL until the bug it names is fixed.
//
//   go test ./tests/ -run Bug      # just these
//   go test ./tests/ -skip Bug     # everything else

import (
	"bufio"
	"github.com/IfenaikeElias/Valleta/server"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Bug 1: headers are stored with the client's casing but looked up lowercase.

func TestBug1_ContentLengthWithStandardCasing(t *testing.T) {
	req, err := parseRaw(t, "POST /files/a.txt HTTP/1.1\r\nHost: x\r\nContent-Length: 5\r\n\r\nhello")
	if err != nil {
		t.Fatal(err)
	}
	if string(req.Body) != "hello" {
		t.Fatalf("body = %q, want %q (Content-Length ignored)", req.Body, "hello")
	}
}

func TestBug1_POSTFromCurlWritesBody(t *testing.T) {
	dir := t.TempDir()
	req, err := parseRaw(t, "POST /files/a.txt HTTP/1.1\r\nHost: x\r\nContent-Length: 5\r\n\r\nhello")
	if err != nil {
		t.Fatal(err)
	}
	r := respond(t, server.FileHandler{}, &server.Server{Directory: dir}, req)
	got, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if r.StatusCode != 201 || string(got) != "hello" {
		t.Fatalf("status %d, file on disk %q, want 201 and %q", r.StatusCode, got, "hello")
	}
}

func TestBug1_GzipWithStandardCasing(t *testing.T) {
	req, err := parseRaw(t, "GET / HTTP/1.1\r\nHost: x\r\nAccept-Encoding: gzip\r\n\r\n")
	if err != nil {
		t.Fatal(err)
	}
	r := respond(t, server.RootHandler{}, &server.Server{}, req)
	if r.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q, want gzip", r.Header.Get("Content-Encoding"))
	}
}

func TestBug1_KeepAliveWithStandardCasing(t *testing.T) {
	c, br := dialServer(t, startServer(t))
	for i := 0; i < 2; i++ {
		fmt.Fprintf(c, "GET /echo/%d HTTP/1.1\r\nHost: x\r\nConnection: keep-alive\r\n\r\n", i)
		if _, err := readResponseErr(br); err != nil {
			t.Fatalf("request %d on kept-alive connection: %v", i, err)
		}
	}
}

// Bug 2: a negative Content-Length panics, which kills the whole process.

func TestBug2_NegativeContentLengthDoesNotPanic(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("ParseRequest panicked (would crash the server): %v", r)
		}
	}()
	if _, err := parseRaw(t, "POST /files/x HTTP/1.1\r\ncontent-length: -1\r\n\r\n"); err == nil {
		t.Fatal("expected an error for negative Content-Length")
	}
}

func TestBug2_OversizedContentLengthRejected(t *testing.T) {
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("ParseRequest panicked (would crash the server): %v", r)
		}
	}()
	// far beyond any sane body; must be refused before allocating
	_, err := parseRaw(t, fmt.Sprintf("POST /files/x HTTP/1.1\r\ncontent-length: %d\r\n\r\n", int64(1)<<62))
	if err == nil {
		t.Fatal("expected an error for oversized Content-Length")
	}
}

func TestBug2_ContentLengthAtLimitAccepted(t *testing.T) {
	body := strings.Repeat("x", server.MaxBodySize)
	req, err := parseRaw(t, fmt.Sprintf("POST /files/x HTTP/1.1\r\ncontent-length: %d\r\n\r\n%s", len(body), body))
	if err != nil {
		t.Fatal(err)
	}
	if len(req.Body) != server.MaxBodySize {
		t.Fatalf("body length %d, want %d", len(req.Body), server.MaxBodySize)
	}
}

// Bug 3: a new bufio.Reader per request drops bytes it already buffered.

func TestBug3_PipelinedRequestsOnOneConnection(t *testing.T) {
	srv, client := tcpPair(t)
	client.Write([]byte("GET /a HTTP/1.1\r\nhost: x\r\n\r\nGET /b HTTP/1.1\r\nhost: x\r\n\r\n"))
	srv.SetReadDeadline(time.Now().Add(time.Second))
	br := bufio.NewReader(srv)

	first, err := server.ParseRequest(br)
	if err != nil || first.URLPath != "/a" {
		t.Fatalf("first request: %v %v", first, err)
	}
	second, err := server.ParseRequest(br)
	if err != nil {
		t.Fatalf("second pipelined request lost: %v", err)
	}
	if second.URLPath != "/b" {
		t.Fatalf("second path = %q, want /b", second.URLPath)
	}
}

func TestBug3_PipelinedRequestsThroughHandleConn(t *testing.T) {
	c, br := dialServer(t, startServer(t))
	// both requests in one write, before reading any response
	fmt.Fprint(c, "GET /echo/a HTTP/1.1\r\nHost: x\r\nConnection: keep-alive\r\n\r\n"+
		"GET /echo/b HTTP/1.1\r\nHost: x\r\nConnection: keep-alive\r\n\r\n")
	for _, want := range []string{"a", "b"} {
		r, err := readResponseErr(br)
		if err != nil {
			t.Fatalf("response %q never arrived: %v", want, err)
		}
		if r.Text != want {
			t.Fatalf("got %q, want %q", r.Text, want)
		}
	}
}

// Bug 4: connections are only closed on "Connection: close"; no read timeouts.

// Connection values other than close/keep-alive used to make HandleConn
// return without closing the socket. Under HTTP/1.1 such a connection should
// stay usable, and still close cleanly once the client asks.
func TestBug4_OtherConnectionHeaderKeepsServingThenCloses(t *testing.T) {
	c, br := dialServer(t, startServer(t))
	fmt.Fprint(c, "GET / HTTP/1.1\r\nhost: x\r\nconnection: upgrade\r\n\r\n")
	readResponse(t, br)
	fmt.Fprint(c, "GET / HTTP/1.1\r\nhost: x\r\nconnection: close\r\n\r\n")
	if _, err := readResponseErr(br); err != nil {
		t.Fatalf("second request after Connection: upgrade: %v", err)
	}
	c.SetReadDeadline(time.Now().Add(time.Second))
	if _, err := br.ReadByte(); err != io.EOF {
		t.Fatalf("server did not close after Connection: close, read gave %v", err)
	}
}

func TestBug4_ServerSocketReleasedWhenClientDisconnects(t *testing.T) {
	addr := startServer(t)
	countFDs := func() int {
		entries, err := os.ReadDir("/proc/self/fd")
		if err != nil {
			t.Skip("needs /proc/self/fd")
		}
		return len(entries)
	}

	before := countFDs()
	for i := 0; i < 20; i++ {
		c, br := dialServer(t, addr)
		fmt.Fprint(c, "GET / HTTP/1.1\r\nhost: x\r\nconnection: keep-alive\r\n\r\n")
		readResponse(t, br)
		c.Close()
	}
	time.Sleep(300 * time.Millisecond)

	if leaked := countFDs() - before; leaked > 2 {
		t.Fatalf("%d server-side sockets still open after clients disconnected", leaked)
	}
}

// Assumes an idle timeout of at most idleBudget; adjust if the fix picks another.
const idleBudget = 5 * time.Second

func TestBug4_IdleConnectionTimesOut(t *testing.T) {
	if testing.Short() {
		t.Skip("slow")
	}
	addr := startServer(t)
	c, err := net.Dial("tcp", addr)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetReadDeadline(time.Now().Add(idleBudget + time.Second))

	_, err = c.Read(make([]byte, 1))
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		t.Fatalf("idle connection still open after %v (slowloris risk)", idleBudget)
	}
}

// Bug 5: HTTP/1.1 connections are persistent unless the client says close.

func TestBug5_HTTP11PersistentByDefault(t *testing.T) {
	c, br := dialServer(t, startServer(t))
	for i := 0; i < 2; i++ {
		fmt.Fprintf(c, "GET /echo/%d HTTP/1.1\r\nhost: x\r\n\r\n", i)
		r, err := readResponseErr(br)
		if err != nil {
			t.Fatalf("request %d: connection closed without Connection: close: %v", i, err)
		}
		if r.Close {
			t.Fatalf("request %d: server sent Connection: close unprompted", i)
		}
	}
}

// Bug 6: go.mod is gitignored, so a fresh clone can't build.

func TestBug6_GoModIsNotGitignored(t *testing.T) {
	data, err := os.ReadFile("../.gitignore")
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if l := strings.TrimSpace(line); l == "go.mod" || l == "go.sum" {
			t.Fatalf(".gitignore excludes %s", l)
		}
	}
}

// Bug 7: without --directory, /files reads and writes the working directory.

func TestBug7_FilesDisabledWithoutDirectory(t *testing.T) {
	t.Chdir(t.TempDir())
	r := respond(t, server.FileHandler{}, &server.Server{}, newReq("POST", "/files/pwned.txt", nil, "x"))
	if _, err := os.Stat("pwned.txt"); err == nil {
		t.Fatal("POST wrote pwned.txt into the server's working directory")
	}
	if r.StatusCode != 404 {
		t.Fatalf("status %d, want 404 when no directory is configured", r.StatusCode)
	}
}

// Smaller: echo edge cases.

func TestBug8_EchoDecodesPercentEncoding(t *testing.T) {
	r := respond(t, server.EchoHandler{}, &server.Server{}, newReq("GET", "/echo/hello%20world", nil, ""))
	if r.Text != "hello world" {
		t.Fatalf("got %q, want %q", r.Text, "hello world")
	}
}

func TestBug8_EchoWithoutTrailingSlash(t *testing.T) {
	r := respond(t, server.EchoHandler{}, &server.Server{}, newReq("GET", "/echo", nil, ""))
	if r.Text != "" {
		t.Fatalf("got %q, want empty echo", r.Text)
	}
}

func TestBug8_EchoRejectsBadPercentEncoding(t *testing.T) {
	r := respond(t, server.EchoHandler{}, &server.Server{}, newReq("GET", "/echo/bad%zz", nil, ""))
	if r.StatusCode != 400 {
		t.Fatalf("status %d, want 400 for malformed escape", r.StatusCode)
	}
}
