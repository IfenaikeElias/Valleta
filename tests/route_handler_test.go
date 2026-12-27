package tests

import (
	"github.com/IfenaikeElias/Valleta/server"
	"net"
	"os"
	"path/filepath"
	"testing"
)

func TestRoutesTable(t *testing.T) {
	want := map[string]server.Handler{"/": server.RootHandler{}, "/echo": server.EchoHandler{}, "/files": server.FileHandler{}}
	if len(server.Routes) != len(want) {
		t.Fatalf("server.Routes = %v", server.Routes)
	}
	for k, h := range want {
		if server.Routes[k] != h {
			t.Errorf("server.Routes[%q] = %T, want %T", k, server.Routes[k], h)
		}
	}
}

func TestCompressIfAllowed(t *testing.T) {
	plain := newReq("GET", "/", nil, "")
	body, enc := server.CompressIfAllowed(plain, []byte("abc"))
	if body != "abc" || enc != "" {
		t.Errorf("without gzip: got %q, %q", body, enc)
	}

	gz := newReq("GET", "/", map[string]string{"accept-encoding": "deflate, gzip;q=1.0"}, "")
	body, enc = server.CompressIfAllowed(gz, []byte("abc"))
	if enc != "gzip" || gunzip(t, body) != "abc" {
		t.Errorf("with gzip: enc %q, body %q", enc, body)
	}
}

func TestDefaultConnection(t *testing.T) {
	cases := []struct {
		version, header, want string
	}{
		{"HTTP/1.1", "", "keep-alive"}, // HTTP/1.1 is persistent by default
		{"HTTP/1.0", "", "close"},      // HTTP/1.0 is not
		{"HTTP/1.1", "close", "close"},
		{"HTTP/1.1", "Close", "close"},
		{"HTTP/1.0", "keep-alive", "keep-alive"},
		{"HTTP/1.0", "Keep-Alive", "keep-alive"},
		{"HTTP/1.1", "upgrade", "keep-alive"},
		{"HTTP/1.1", "Upgrade, close", "close"},
	}
	for _, tc := range cases {
		r := newReq("GET", "/", nil, "")
		r.HTTPVersion = tc.version
		if tc.header != "" {
			r.HeaderMap["connection"] = tc.header
		}
		if got := server.DefaultConnection(r); got != tc.want {
			t.Errorf("%s with Connection %q = %q, want %q", tc.version, tc.header, got, tc.want)
		}
	}
}

func respond(t *testing.T, h server.Handler, s *server.Server, req *server.HTTP_Request) response {
	t.Helper()
	return serve(t, func(c net.Conn) { h.Respond(c, req, s) })
}

func TestRootHandler(t *testing.T) {
	r := respond(t, server.RootHandler{}, &server.Server{}, newReq("GET", "/", nil, ""))
	if r.StatusCode != 200 || r.Text != "Hey This is root" || r.Header.Get("Content-Type") != "text/plain" {
		t.Fatalf("got %d %q %v", r.StatusCode, r.Text, r.Header)
	}
}

func TestEchoHandler(t *testing.T) {
	r := respond(t, server.EchoHandler{}, &server.Server{}, newReq("GET", "/echo/apple/pie", nil, ""))
	if r.StatusCode != 200 || r.Text != "apple/pie" {
		t.Fatalf("got %d %q", r.StatusCode, r.Text)
	}
}

func TestEchoHandler_Gzip(t *testing.T) {
	req := newReq("GET", "/echo/abc", map[string]string{"accept-encoding": "gzip"}, "")
	r := respond(t, server.EchoHandler{}, &server.Server{}, req)
	if r.Header.Get("Content-Encoding") != "gzip" || gunzip(t, r.Text) != "abc" {
		t.Fatalf("got %v %q", r.Header, r.Text)
	}
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestFileHandler_GET(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "page.html"), "<p>hi</p>")
	writeFile(t, filepath.Join(dir, "data.json"), `{"a":1}`)
	writeFile(t, filepath.Join(dir, "blob.valletaunknown"), "raw")
	writeFile(t, filepath.Join(dir, "sub", "nested.html"), "nested")
	s := &server.Server{Directory: dir}

	cases := []struct {
		path, body, ctype string
	}{
		{"/files/page.html", "<p>hi</p>", "text/html; charset=utf-8"},
		{"/files/data.json", `{"a":1}`, "application/json"},
		{"/files/blob.valletaunknown", "raw", "application/octet-stream"},
		{"/files/sub/nested.html", "nested", "text/html; charset=utf-8"},
		{"/files/sub/../page.html", "<p>hi</p>", "text/html; charset=utf-8"},
	}
	for _, tc := range cases {
		r := respond(t, server.FileHandler{}, s, newReq("GET", tc.path, nil, ""))
		if r.StatusCode != 200 || r.Text != tc.body || r.Header.Get("Content-Type") != tc.ctype {
			t.Errorf("%s: got %d %q %q", tc.path, r.StatusCode, r.Text, r.Header.Get("Content-Type"))
		}
	}
}

func TestFileHandler_GETGzipNegotiation(t *testing.T) {
	dir := t.TempDir()
	writeFile(t, filepath.Join(dir, "page.html"), "<p>hi</p>")
	req := newReq("GET", "/files/page.html", map[string]string{"accept-encoding": "gzip"}, "")
	r := respond(t, server.FileHandler{}, &server.Server{Directory: dir}, req)
	if r.Header.Get("Content-Encoding") != "gzip" || gunzip(t, r.Text) != "<p>hi</p>" {
		t.Fatalf("got %v %q", r.Header, r.Text)
	}
}

func TestFileHandler_GETPrecompressedGz(t *testing.T) {
	dir := t.TempDir()
	gz := server.CompressResponsebody("already zipped")
	writeFile(t, filepath.Join(dir, "a.txt.gz"), gz)
	// served as-is with gzip encoding, even though the client didn't ask
	r := respond(t, server.FileHandler{}, &server.Server{Directory: dir}, newReq("GET", "/files/a.txt.gz", nil, ""))
	if r.Header.Get("Content-Encoding") != "gzip" || r.Text != gz {
		t.Fatalf("got %v, body changed: %v", r.Header, r.Text != gz)
	}
}

func TestFileHandler_GETErrors(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "public")
	writeFile(t, filepath.Join(root, "secret.txt"), "top secret")
	if err := os.MkdirAll(filepath.Join(dir, "adir"), 0o755); err != nil {
		t.Fatal(err)
	}
	s := &server.Server{Directory: dir}

	cases := []struct {
		path   string
		status int
	}{
		{"/files/missing.txt", 404},
		{"/files/../secret.txt", 404},    // traversal stays inside dir
		{"/files/../../secret.txt", 404}, // ...however deep
		{"/files/adir", 500},             // directories can't be read
		{"/filesystem", 404},             // wrong prefix
	}
	for _, tc := range cases {
		r := respond(t, server.FileHandler{}, s, newReq("GET", tc.path, nil, ""))
		if r.StatusCode != tc.status {
			t.Errorf("%s: status %d, want %d (body %q)", tc.path, r.StatusCode, tc.status, r.Text)
		}
		if r.Text == "top secret" {
			t.Errorf("%s: leaked file outside directory", tc.path)
		}
	}
}

func TestFileHandler_POST(t *testing.T) {
	dir := t.TempDir()
	s := &server.Server{Directory: dir}

	for path, want := range map[string]string{
		"new.txt":          "New content on the server.",
		"deep/er/file.txt": "nested",
	} {
		r := respond(t, server.FileHandler{}, s, newReq("POST", "/files/"+path, nil, want))
		if r.StatusCode != 201 {
			t.Fatalf("%s: status %d %q", path, r.StatusCode, r.Text)
		}
		got, err := os.ReadFile(filepath.Join(dir, path))
		if err != nil || string(got) != want {
			t.Fatalf("%s: on disk %q, err %v", path, got, err)
		}
	}
}

func TestFileHandler_POSTTraversalStaysInside(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "public")
	s := &server.Server{Directory: dir}
	respond(t, server.FileHandler{}, s, newReq("POST", "/files/../escaped.txt", nil, "x"))
	if _, err := os.Stat(filepath.Join(root, "escaped.txt")); err == nil {
		t.Fatal("POST wrote outside the directory")
	}
	if _, err := os.Stat(filepath.Join(dir, "escaped.txt")); err != nil {
		t.Fatalf("expected file written inside directory: %v", err)
	}
}

func TestFileHandler_POSTCannotCreate(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "taken"), 0o755); err != nil {
		t.Fatal(err)
	}
	r := respond(t, server.FileHandler{}, &server.Server{Directory: dir}, newReq("POST", "/files/taken", nil, "x"))
	if r.StatusCode != 500 {
		t.Fatalf("status %d, want 500 when target is a directory", r.StatusCode)
	}
}

func TestFileHandler_MethodNotAllowed(t *testing.T) {
	for _, m := range []string{"PUT", "DELETE", "PATCH"} {
		r := respond(t, server.FileHandler{}, &server.Server{Directory: t.TempDir()}, newReq(m, "/files/a", nil, ""))
		if r.StatusCode != 405 {
			t.Errorf("%s: status %d, want 405", m, r.StatusCode)
		}
	}
}
