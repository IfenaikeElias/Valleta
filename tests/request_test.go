package tests

// Tests for reading requests off the wire: parsing (ParseRequest), how
// HandleConn answers requests it cannot parse (400 / 431), and the 1 MB
// header-size limit.

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/IfenaikeElias/Valleta/server"
)

// ---- parsing valid requests ----

// header looks a key up case-insensitively so these tests describe
// behaviour rather than how keys happen to be stored.
func header(r *server.HTTP_Request, key string) (string, bool) {
	for k, v := range r.HeaderMap {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return "", false
}

func TestParseRequest_RequestLineAndHeaders(t *testing.T) {
	req, err := parseRaw(t, "GET /echo/hi HTTP/1.1\r\nHost: localhost:8080\r\nUser-Agent:  curl/8.0 \r\n\r\n")
	if err != nil {
		t.Fatal(err)
	}
	if req.Method != "GET" || req.URLPath != "/echo/hi" || req.HTTPVersion != "HTTP/1.1" {
		t.Fatalf("request line = %q %q %q", req.Method, req.URLPath, req.HTTPVersion)
	}
	if v, _ := header(req, "host"); v != "localhost:8080" {
		t.Errorf("host = %q, want value containing its own colon kept intact", v)
	}
	if v, _ := header(req, "user-agent"); v != "curl/8.0" {
		t.Errorf("user-agent = %q, want trimmed value", v)
	}
	if len(req.Body) != 0 {
		t.Errorf("body = %q, want empty without Content-Length", req.Body)
	}
}

func TestParseRequest_ReadsBodyByContentLength(t *testing.T) {
	req, err := parseRaw(t, "POST /files/a HTTP/1.1\r\ncontent-length: 5\r\n\r\nhelloEXTRA")
	if err != nil {
		t.Fatal(err)
	}
	if string(req.Body) != "hello" {
		t.Fatalf("body = %q, want %q", req.Body, "hello")
	}
}

// ---- malformed requests: ErrBadRequest and 400 ----

// Requests the client got wrong: the server should answer 400 and close.
var malformedRequests = map[string]string{
	"request line too short":  "GET /\r\n\r\n",
	"request line too long":   "GET / HTTP/1.1 extra\r\n\r\n",
	"blank request line":      "\r\n\r\n",
	"header without colon":    "GET / HTTP/1.1\r\nnotaheader\r\n\r\n",
	"non-numeric length":      "POST / HTTP/1.1\r\nContent-Length: abc\r\n\r\n",
	"negative length":         "POST / HTTP/1.1\r\nContent-Length: -1\r\n\r\n",
	"length over MaxBodySize": fmt.Sprintf("POST / HTTP/1.1\r\nContent-Length: %d\r\n\r\n", server.MaxBodySize+1),
}

func TestParseRequest_MalformedIsErrBadRequest(t *testing.T) {
	for name, raw := range malformedRequests {
		t.Run(name, func(t *testing.T) {
			_, err := parseRaw(t, raw)
			if !errors.Is(err, server.ErrBadRequest) {
				t.Fatalf("err = %v, want it to wrap ErrBadRequest", err)
			}
		})
	}
}

// I/O failures (client hung up or sent too little) are not the client's
// syntax being wrong, so they must not be reported as ErrBadRequest.
func TestParseRequest_IOErrorsAreNotBadRequest(t *testing.T) {
	cases := map[string]string{
		"empty connection":         "",
		"headers cut off":          "GET / HTTP/1.1\r\nHost: x\r\n",
		"body shorter than length": "POST / HTTP/1.1\r\nContent-Length: 10\r\n\r\nabc",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := parseRaw(t, raw)
			if err == nil {
				t.Fatal("expected an error")
			}
			if errors.Is(err, server.ErrBadRequest) {
				t.Fatalf("err = %v, should not wrap ErrBadRequest", err)
			}
		})
	}
}

func TestHandleConn_MalformedRequestGets400AndCloses(t *testing.T) {
	addr := startServer(t)
	for name, raw := range malformedRequests {
		t.Run(name, func(t *testing.T) {
			c, br := dialServer(t, addr)
			fmt.Fprint(c, raw)
			r := readResponse(t, br)
			if r.StatusCode != 400 {
				t.Fatalf("status = %d, want 400", r.StatusCode)
			}
			if !r.Close {
				t.Error("response should carry Connection: close")
			}
			if _, err := br.ReadByte(); err != io.EOF {
				t.Errorf("expected server to close the connection, got %v", err)
			}
		})
	}
}

func TestHandleConn_BadRequestAfterGoodOneOnKeepAlive(t *testing.T) {
	c, br := dialServer(t, startServer(t))

	fmt.Fprint(c, "GET /echo/ok HTTP/1.1\r\nHost: x\r\n\r\n")
	if r := readResponse(t, br); r.StatusCode != 200 || r.Text != "ok" {
		t.Fatalf("first request: got %d %q", r.StatusCode, r.Text)
	}

	fmt.Fprint(c, "GET /echo/x HTTP/1.1\r\nbroken header\r\n\r\n")
	if r := readResponse(t, br); r.StatusCode != 400 {
		t.Fatalf("second request: status = %d, want 400", r.StatusCode)
	}
	if _, err := br.ReadByte(); err != io.EOF {
		t.Errorf("expected server to close after 400, got %v", err)
	}
}

// A client that just disconnects should get nothing back, not a 400.
func TestHandleConn_DisconnectSendsNoResponse(t *testing.T) {
	c, br := dialServer(t, startServer(t))
	fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: x\r\n") // no terminating blank line
	c.(interface{ CloseWrite() error }).CloseWrite()
	if b, err := br.ReadByte(); err != io.EOF {
		t.Fatalf("expected EOF with no response, got byte %q err %v", b, err)
	}
}

// ---- header size limit: ErrHeaderTooLarge and 431 ----

// endless yields the same byte forever and never a '\n'.
type endless byte

func (e endless) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = byte(e)
	}
	return len(p), nil
}

func TestParseRequest_HeaderSizeLimit(t *testing.T) {
	const max = server.MaxReadableHeaderSize
	reqLine := "GET / HTTP/1.1\r\n"

	// a single "x-big: aaa...\r\n" header line whose total length is n
	bigHeader := func(n int) string {
		return "x-big: " + strings.Repeat("a", n-len("x-big: \r\n")) + "\r\n"
	}

	cases := []struct {
		name   string
		raw    string
		tooBig bool
	}{
		{
			// request line + header + final blank line land exactly on the limit
			name: "exactly at limit",
			raw:  reqLine + bigHeader(max-len(reqLine)-2) + "\r\n",
		},
		{
			name:   "one byte over the limit",
			raw:    reqLine + bigHeader(max-len(reqLine)-1) + "\r\n",
			tooBig: true,
		},
		{
			name:   "single huge header line",
			raw:    reqLine + bigHeader(2*max) + "\r\n",
			tooBig: true,
		},
		{
			// each header is small; the limit is on the whole section
			name:   "many small headers adding up",
			raw:    reqLine + strings.Repeat("x-h: 0123456789012345678901234567890123456789\r\n", max/40) + "\r\n",
			tooBig: true,
		},
		{
			name:   "huge request line",
			raw:    "GET /" + strings.Repeat("a", max) + " HTTP/1.1\r\n\r\n",
			tooBig: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := parseRaw(t, tc.raw)
			if tc.tooBig {
				if !errors.Is(err, server.ErrHeaderTooLarge) {
					t.Fatalf("err = %v, want ErrHeaderTooLarge", err)
				}
				// still a bad request, so HandleConn answers 400
				if !errors.Is(err, server.ErrBadRequest) {
					t.Fatalf("err = %v, should also match ErrBadRequest", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if req.Method != "GET" || req.HeaderMap["x-big"] == "" {
				t.Fatalf("request not parsed: %+v", req)
			}
		})
	}
}

// The limit must stop reading, not just reject afterwards: a line that
// never ends would otherwise be buffered until the process runs out of memory.
func TestParseRequest_StopsReadingEndlessLine(t *testing.T) {
	for name, prefix := range map[string]string{
		"request line": "",
		"header line":  "GET / HTTP/1.1\r\nx-big: ",
	} {
		t.Run(name, func(t *testing.T) {
			br := bufio.NewReader(&prefixed{prefix: prefix, rest: endless('a')})
			if _, err := server.ParseRequest(br); !errors.Is(err, server.ErrHeaderTooLarge) {
				t.Fatalf("err = %v, want ErrHeaderTooLarge", err)
			}
		})
	}
}

// Headers under the limit must not eat into the next request on a kept-alive
// connection: the budget is per request, not per connection.
func TestParseRequest_BudgetResetsPerRequest(t *testing.T) {
	// two requests, each using ~60% of the limit
	h := "x-big: " + strings.Repeat("a", server.MaxReadableHeaderSize*6/10) + "\r\n"
	one := "GET /a HTTP/1.1\r\n" + h + "\r\n"
	raw := one + strings.Replace(one, "/a", "/b", 1)

	br := bufio.NewReader(strings.NewReader(raw))
	for _, want := range []string{"/a", "/b"} {
		req, err := server.ParseRequest(br)
		if err != nil {
			t.Fatalf("request %s: %v", want, err)
		}
		if req.URLPath != want {
			t.Fatalf("path = %q, want %q", req.URLPath, want)
		}
	}
}

func TestHandleConn_OversizedHeaderGets431AndCloses(t *testing.T) {
	c, br := dialServer(t, startServer(t))
	big := strings.Repeat("a", server.MaxReadableHeaderSize)
	go fmt.Fprintf(c, "GET / HTTP/1.1\r\nx-big: %s\r\n\r\n", big)
	r := readResponse(t, br)
	if r.StatusCode != 431 {
		t.Fatalf("status = %d, want 431", r.StatusCode)
	}
	if r.Status != "431 Request Header Fields Too Large" || !r.Close {
		t.Errorf("status line %q, close=%v", r.Status, r.Close)
	}
}

// prefixed reads prefix first, then rest.
type prefixed struct {
	prefix string
	rest   endless
}

func (p *prefixed) Read(b []byte) (int, error) {
	if p.prefix != "" {
		n := copy(b, p.prefix)
		p.prefix = p.prefix[n:]
		return n, nil
	}
	return p.rest.Read(b)
}

// ---- query parameters: split off the path into Params ----

func TestParseRequest_QueryParams(t *testing.T) {
	cases := []struct {
		name, target, path string
		params             map[string][]string
	}{
		{"no query", "/echo/hi", "/echo/hi", map[string][]string{}},
		{"single", "/?lang=en", "/", map[string][]string{"lang": {"en"}}},
		{"several", "/echo/hi?a=1&b=2", "/echo/hi", map[string][]string{"a": {"1"}, "b": {"2"}}},
		{"repeated key", "/x?tag=a&tag=b", "/x", map[string][]string{"tag": {"a", "b"}}},
		{"percent and plus decoded", "/x?q=a%20b+c", "/x", map[string][]string{"q": {"a b c"}}},
		{"key without value", "/x?debug", "/x", map[string][]string{"debug": {""}}},
		{"empty query", "/x?", "/x", map[string][]string{}},
		{"? inside value", "/x?next=/a?b", "/x", map[string][]string{"next": {"/a?b"}}},
		{"path stays encoded", "/echo/a%20b?x=1", "/echo/a%20b", map[string][]string{"x": {"1"}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req, err := parseRaw(t, "GET "+tc.target+" HTTP/1.1\r\nHost: x\r\n\r\n")
			if err != nil {
				t.Fatal(err)
			}
			if req.URLPath != tc.path {
				t.Errorf("URLPath = %q, want %q", req.URLPath, tc.path)
			}
			if fmt.Sprint(map[string][]string(req.Params)) != fmt.Sprint(tc.params) {
				t.Errorf("Params = %v, want %v", req.Params, tc.params)
			}
		})
	}
}

func TestParseRequest_MalformedQueryIsBadRequest(t *testing.T) {
	for _, target := range []string{"/x?q=%zz", "/x?q=%", "/x?a=1;b=2"} {
		_, err := parseRaw(t, "GET "+target+" HTTP/1.1\r\nHost: x\r\n\r\n")
		if !errors.Is(err, server.ErrBadRequest) {
			t.Errorf("%s: err = %v, want ErrBadRequest", target, err)
		}
	}
}

// The bugs a query string used to cause: routing and handlers saw "?..."
// as part of the path.
func TestHandleConn_QueryStringDoesNotBreakRoutes(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatal(err)
	}
	routes := map[string]server.Handler{
		"/":      server.RootHandler{},
		"/echo":  server.EchoHandler{},
		"/files": server.FileHandler{},
	}
	cases := []struct {
		target string
		status int
		body   string
	}{
		{"/?lang=en", 200, "Hey This is root"}, // was 404
		{"/echo?x=1", 200, ""},                 // was 404
		{"/echo/hi?x=1", 200, "hi"},            // echoed "hi?x=1"
		{"/echo/a%20b?q=a%20b", 200, "a b"},    // echoed "a b?q=a b"
		{"/files/a.txt?v=2", 200, "hi"},        // looked for a file named "a.txt?v=2"
		{"/echo/x?q=%zz", 400, ""},             // malformed query
	}
	for _, tc := range cases {
		t.Run(tc.target, func(t *testing.T) {
			srv, client := tcpPair(t)
			go (&server.Server{Router: routes, Directory: dir}).HandleConn(srv)
			fmt.Fprintf(client, "GET %s HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n", tc.target)
			r := readResponse(t, clientReader(client))
			if r.StatusCode != tc.status {
				t.Fatalf("status = %d, want %d", r.StatusCode, tc.status)
			}
			if tc.status == 200 && r.Text != tc.body {
				t.Fatalf("body = %q, want %q", r.Text, tc.body)
			}
		})
	}
}
