package tests

import (
	"bufio"
	"encoding/base64"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/IfenaikeElias/Valleta/server"
)

// secretHandler stands in for the protected route: reaching it means auth passed.
type secretHandler struct{}

func (secretHandler) Respond(conn net.Conn, req *server.HTTP_Request, s *server.Server) {
	s.SendResponse(conn, server.HTTP_Response{Status: "200 OK", Body: "secret", Connection: "close"})
}

func checkCreds(user, pass string) bool { return user == "alice" && pass == "s3cret" }

func basic(userpass string) string {
	return "Basic " + base64.StdEncoding.EncodeToString([]byte(userpass))
}

// authRespond runs BasicAuthHandler with the given Authorization header ("" = none).
func authRespond(t *testing.T, h server.BasicAuthHandler, authorization string) response {
	t.Helper()
	headers := map[string]string{}
	if authorization != "" {
		headers["authorization"] = authorization
	}
	req := newReq("GET", "/files/x", headers, "")
	return serve(t, func(c net.Conn) { h.Respond(c, req, &server.Server{}) })
}

func assertUnauthorized(t *testing.T, r response) {
	t.Helper()
	if r.StatusCode != 401 {
		t.Fatalf("status = %d, want 401", r.StatusCode)
	}
	if r.Status != "401 Unauthorized" {
		t.Errorf("status line = %q, want %q", r.Status, "401 Unauthorized")
	}
	if got, want := r.Header.Get("WWW-Authenticate"), `Basic realm="valleta"`; got != want {
		t.Errorf("WWW-Authenticate = %q, want %q", got, want)
	}
	if r.Text == "secret" {
		t.Error("protected handler ran despite failed auth")
	}
}

func TestBasicAuth_ValidCredentialsReachNext(t *testing.T) {
	h := server.BasicAuthHandler{Next: secretHandler{}, Validator: checkCreds}
	for name, auth := range map[string]string{
		"standard":                 basic("alice:s3cret"),
		"lowercase scheme":         "basic " + base64.StdEncoding.EncodeToString([]byte("alice:s3cret")),
		"extra spaces after Basic": "Basic    " + base64.StdEncoding.EncodeToString([]byte("alice:s3cret")),
	} {
		t.Run(name, func(t *testing.T) {
			r := authRespond(t, h, auth)
			if r.StatusCode != 200 || r.Text != "secret" {
				t.Fatalf("got %d %q, want 200 \"secret\"", r.StatusCode, r.Text)
			}
			if r.Header.Get("WWW-Authenticate") != "" {
				t.Error("WWW-Authenticate should only be sent on 401")
			}
		})
	}
}

func TestBasicAuth_RejectsBadCredentials(t *testing.T) {
	h := server.BasicAuthHandler{Next: secretHandler{}, Validator: checkCreds}
	for name, auth := range map[string]string{
		"no header":         "",
		"wrong scheme":      "Bearer " + base64.StdEncoding.EncodeToString([]byte("alice:s3cret")),
		"scheme only":       "Basic",
		"invalid base64":    "Basic !!!not-base64!!!",
		"no colon":          basic("alices3cret"),
		"wrong password":    basic("alice:wrong"),
		"wrong user":        basic("bob:s3cret"),
		"empty credentials": basic(":"),
	} {
		t.Run(name, func(t *testing.T) {
			assertUnauthorized(t, authRespond(t, h, auth))
		})
	}
}

// Only the first colon separates user from password (RFC 7617), so
// passwords may contain colons.
func TestBasicAuth_PasswordMayContainColon(t *testing.T) {
	var gotUser, gotPass string
	h := server.BasicAuthHandler{Next: secretHandler{}, Validator: func(u, p string) bool {
		gotUser, gotPass = u, p
		return true
	}}
	r := authRespond(t, h, basic("alice:pa:ss:word"))
	if r.StatusCode != 200 {
		t.Fatalf("status = %d, want 200", r.StatusCode)
	}
	if gotUser != "alice" || gotPass != "pa:ss:word" {
		t.Fatalf("validator got (%q, %q), want (\"alice\", \"pa:ss:word\")", gotUser, gotPass)
	}
}

func TestBasicAuth_NilValidatorDenies(t *testing.T) {
	h := server.BasicAuthHandler{Next: secretHandler{}}
	assertUnauthorized(t, authRespond(t, h, basic("alice:s3cret")))
}

// End to end: real parsing, routing and FileHandler behind the auth wrapper.
func TestBasicAuth_ProtectsFilesThroughHandleConn(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	routes := map[string]server.Handler{
		"/files": server.BasicAuthHandler{Next: server.FileHandler{}, Validator: checkCreds},
	}

	send := func(authLine string) response {
		srv, client := tcpPair(t)
		go (&server.Server{Router: routes, Directory: dir}).HandleConn(srv)
		fmt.Fprintf(client, "GET /files/a.txt HTTP/1.1\r\nHost: x\r\n%sConnection: close\r\n\r\n", authLine)
		return readResponse(t, clientReader(client))
	}

	assertUnauthorized(t, send(""))
	assertUnauthorized(t, send("Authorization: "+basic("alice:wrong")+"\r\n"))

	// header name casing must not matter
	r := send("aUtHoRiZaTiOn: " + basic("alice:s3cret") + "\r\n")
	if r.StatusCode != 200 || r.Text != "hi" {
		t.Fatalf("with valid credentials: got %d %q, want 200 \"hi\"", r.StatusCode, r.Text)
	}
}

// Other routes stay public when only /files is wrapped.
func TestBasicAuth_OnlyWrappedRouteIsProtected(t *testing.T) {
	routes := map[string]server.Handler{
		"/":      server.RootHandler{},
		"/files": server.BasicAuthHandler{Next: server.FileHandler{}, Validator: checkCreds},
	}
	srv, client := tcpPair(t)
	go (&server.Server{Router: routes}).HandleConn(srv)
	fmt.Fprint(client, "GET / HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if r := readResponse(t, clientReader(client)); r.StatusCode != 200 {
		t.Fatalf("root status = %d, want 200 without credentials", r.StatusCode)
	}
}

func clientReader(c net.Conn) *bufio.Reader {
	c.SetReadDeadline(time.Now().Add(2 * time.Second))
	return bufio.NewReader(c)
}
