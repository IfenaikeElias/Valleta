package tests

import (
	"github.com/IfenaikeElias/Valleta/server"
	"net"
	"strings"
	"testing"
)

func routeTo(t *testing.T, s *server.Server, req *server.HTTP_Request) response {
	t.Helper()
	return serve(t, func(c net.Conn) { s.Route(c, req) })
}

func TestRoute_DispatchesByFirstSegment(t *testing.T) {
	s := &server.Server{Router: server.Routes, Directory: t.TempDir()}
	cases := []struct {
		path   string
		status int
		body   string
	}{
		{"/", 200, "Hey This is root"},
		{"/echo/abc", 200, "abc"},
		{"/echo/a/b/c", 200, "a/b/c"},
		{"/files/missing.txt", 404, "file you requested does not exist"},
	}
	for _, tc := range cases {
		r := routeTo(t, s, newReq("GET", tc.path, nil, ""))
		if r.StatusCode != tc.status || r.Text != tc.body {
			t.Errorf("%s: got %d %q, want %d %q", tc.path, r.StatusCode, r.Text, tc.status, tc.body)
		}
	}
}

func TestRoute_UnknownPathGets404Page(t *testing.T) {
	s := &server.Server{Router: server.Routes}
	for _, p := range []string{"/nope", "/echoes/abc", "/user-agent"} {
		r := routeTo(t, s, newReq("GET", p, nil, ""))
		if r.StatusCode != 404 || r.Header.Get("Content-Type") != "text/html" || !strings.Contains(r.Text, "404") {
			t.Errorf("%s: got %d %q %q", p, r.StatusCode, r.Header.Get("Content-Type"), r.Text)
		}
	}
}

func TestRoute_404PageGzip(t *testing.T) {
	s := &server.Server{Router: server.Routes}
	r := routeTo(t, s, newReq("GET", "/nope", map[string]string{"accept-encoding": "gzip"}, ""))
	if r.Header.Get("Content-Encoding") != "gzip" || !strings.Contains(gunzip(t, r.Text), "404") {
		t.Fatalf("got %v", r.Header)
	}
}

func TestRoute_CustomHandlerCanBeAdded(t *testing.T) {
	// Open/closed: a new route plugs in without touching route()
	s := &server.Server{Router: map[string]server.Handler{"/echo": server.EchoHandler{}, "/hi": server.RootHandler{}}}
	if r := routeTo(t, s, newReq("GET", "/hi", nil, "")); r.StatusCode != 200 {
		t.Fatalf("custom route status %d", r.StatusCode)
	}
	// with no "/" registered the root falls through to 404
	if r := routeTo(t, s, newReq("GET", "/", nil, "")); r.StatusCode != 404 {
		t.Fatalf("unregistered root status %d", r.StatusCode)
	}
}
