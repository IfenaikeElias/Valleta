package tests

import (
	"valleta/server"

	"bufio"
	"errors"
	"io"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestBuildResponseheader_AllFields(t *testing.T) {
	h := string(server.BuildResponseHeader("HTTP/1.1 200 OK", "close", "text/plain", "gzip", 42))

	if !strings.HasPrefix(h, "HTTP/1.1 200 OK\r\n") {
		t.Errorf("status line missing: %q", h)
	}
	if !strings.HasSuffix(h, "\r\n\r\n") {
		t.Errorf("header block not terminated by blank line: %q", h)
	}
	for _, want := range []string{
		"Connection: close\r\n",
		"Content-Type: text/plain\r\n",
		"Content-Encoding: gzip\r\n",
		"Content-Length: 42\r\n",
		"Server: " + server.ServerName + "\r\n",
	} {
		if !strings.Contains(h, want) {
			t.Errorf("missing %q in %q", want, h)
		}
	}

	resp, err := http.ReadResponse(bufio.NewReader(strings.NewReader(h)), nil)
	if err != nil {
		t.Fatalf("not a valid HTTP response head: %v", err)
	}
	if _, err := http.ParseTime(resp.Header.Get("Date")); err != nil {
		t.Errorf("Date %q not in HTTP format: %v", resp.Header.Get("Date"), err)
	}
}

func TestBuildResponseheader_DefaultsAndOmissions(t *testing.T) {
	h := string(server.BuildResponseHeader("HTTP/1.1 204 No Content", "", "", "", 0))
	if !strings.Contains(h, "Connection: keep-alive\r\n") {
		t.Errorf("empty connection type should default to keep-alive: %q", h)
	}
	if strings.Contains(h, "Content-Type") || strings.Contains(h, "Content-Encoding") {
		t.Errorf("empty content type/encoding should be omitted: %q", h)
	}
	if !strings.Contains(h, "Content-Length: 0\r\n") {
		t.Errorf("Content-Length always sent: %q", h)
	}
}

func TestSendResponse_WritesHeadersAndBody(t *testing.T) {
	s := &server.Server{}
	r := serve(t, func(c net.Conn) {
		s.SendResponse("201 Created", c, "made it", "keep-alive", "text/plain", "gzip")
	})
	if r.StatusCode != 201 || r.Text != "made it" {
		t.Fatalf("got %d %q", r.StatusCode, r.Text)
	}
	if r.Header.Get("Content-Type") != "text/plain" || r.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("headers = %v", r.Header)
	}
}

func TestSendResponse_VariadicHeaderArgs(t *testing.T) {
	s := &server.Server{}
	cases := []struct {
		args               []string
		conn, ctype, encod string
	}{
		{nil, "keep-alive", "", ""},
		{[]string{"close"}, "close", "", ""},
		{[]string{"close", "text/html"}, "close", "text/html", ""},
		{[]string{"close", "text/html", "gzip"}, "close", "text/html", "gzip"},
	}
	for _, tc := range cases {
		r := serve(t, func(c net.Conn) { s.SendResponse("200 OK", c, "x", tc.args...) })
		// net/http moves "Connection: close" out of Header into resp.Close
		got := r.Header.Get("Connection")
		if r.Close {
			got = "close"
		}
		if got != tc.conn {
			t.Errorf("args %v: Connection = %q, want %q", tc.args, got, tc.conn)
		}
		if got := r.Header.Get("Content-Type"); got != tc.ctype {
			t.Errorf("args %v: Content-Type = %q, want %q", tc.args, got, tc.ctype)
		}
		if got := r.Header.Get("Content-Encoding"); got != tc.encod {
			t.Errorf("args %v: Content-Encoding = %q, want %q", tc.args, got, tc.encod)
		}
	}
}

func TestSendResponse_DropsUnsupportedEncoding(t *testing.T) {
	s := &server.Server{}
	r := serve(t, func(c net.Conn) { s.SendResponse("200 OK", c, "x", "close", "text/plain", "br") })
	if enc := r.Header.Get("Content-Encoding"); enc != "" {
		t.Fatalf("Content-Encoding = %q, want it dropped", enc)
	}
}

func TestSendResponse_ClosesOnConnectionClose(t *testing.T) {
	s := &server.Server{}
	srv, client := tcpPair(t)
	s.SendResponse("200 OK", srv, "bye", "Close")

	client.SetReadDeadline(time.Now().Add(2 * time.Second))
	br := bufio.NewReader(client)
	readResponse(t, br)
	if _, err := br.ReadByte(); err != io.EOF {
		t.Fatalf("expected EOF after Connection: close, got %v", err)
	}
}

func TestSendResponse_KeepsConnectionOpenOnKeepAlive(t *testing.T) {
	s := &server.Server{}
	srv, client := tcpPair(t)
	s.SendResponse("200 OK", srv, "still here", "keep-alive")

	client.SetReadDeadline(time.Now().Add(300 * time.Millisecond))
	br := bufio.NewReader(client)
	readResponse(t, br)
	_, err := br.ReadByte()
	var ne net.Error
	if !errors.As(err, &ne) || !ne.Timeout() {
		t.Fatalf("expected connection to stay open (read timeout), got %v", err)
	}
}
