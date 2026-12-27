package tests

import (
	"github.com/IfenaikeElias/Valleta/server"
	"bufio"
	"bytes"
	"compress/gzip"
	"io"
	"net"
	"net/http"
	"testing"
	"time"
)

// Shared helpers for the test suite. net/http is only used here as an
// independent HTTP parser to check what the server writes on the wire.

// tcpPair returns both ends of a real loopback TCP connection.
func tcpPair(t *testing.T) (srv, client net.Conn) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			accepted <- nil
			return
		}
		accepted <- c
	}()

	client, err = net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	srv = <-accepted
	if srv == nil {
		t.Fatal("accept failed")
	}
	t.Cleanup(func() {
		srv.Close()
		client.Close()
	})
	return srv, client
}

// parseRaw sends raw bytes over a loopback connection and runs ParseRequest on them.
func parseRaw(t *testing.T, raw string) (*server.HTTP_Request, error) {
	t.Helper()
	srv, client := tcpPair(t)
	go func() {
		client.Write([]byte(raw))
		client.(*net.TCPConn).CloseWrite()
	}()
	srv.SetReadDeadline(time.Now().Add(2 * time.Second))
	return server.ParseRequest(bufio.NewReader(srv))
}

// newReq builds a request the way ParseRequest is documented to:
// header keys lowercase.
func newReq(method, path string, headers map[string]string, body string) *server.HTTP_Request {
	h := make(map[string]string, len(headers))
	for k, v := range headers {
		h[k] = v
	}
	return &server.HTTP_Request{
		Method:      method,
		URLPath:     path,
		HTTPVersion: "HTTP/1.1",
		HeaderMap:   h,
		Body:        []byte(body),
	}
}

type response struct {
	*http.Response
	Text string
}

func readResponseErr(br *bufio.Reader) (response, error) {
	resp, err := http.ReadResponse(br, nil)
	if err != nil {
		return response{}, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return response{}, err
	}
	return response{resp, string(body)}, nil
}

func readResponse(t *testing.T, br *bufio.Reader) response {
	t.Helper()
	r, err := readResponseErr(br)
	if err != nil {
		t.Fatalf("reading response: %v", err)
	}
	return r
}

// serve runs fn against the server end of a fresh connection and returns
// the parsed response seen by the client.
func serve(t *testing.T, fn func(conn net.Conn)) response {
	t.Helper()
	srv, client := tcpPair(t)
	go fn(srv)
	client.SetReadDeadline(time.Now().Add(2 * time.Second))
	return readResponse(t, bufio.NewReader(client))
}

func gunzip(t *testing.T, data string) string {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader([]byte(data)))
	if err != nil {
		t.Fatalf("not valid gzip: %v", err)
	}
	out, err := io.ReadAll(zr)
	if err != nil {
		t.Fatalf("gunzip: %v", err)
	}
	return string(out)
}
