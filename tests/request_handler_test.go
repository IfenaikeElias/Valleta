package tests

import (
	"github.com/IfenaikeElias/Valleta/server"
	"strings"
	"testing"
)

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

func TestParseRequest_Errors(t *testing.T) {
	cases := map[string]string{
		"empty connection":         "",
		"request line too short":   "GET /\r\n\r\n",
		"request line too long":    "GET / HTTP/1.1 extra\r\n\r\n",
		"header without colon":     "GET / HTTP/1.1\r\nnotaheader\r\n\r\n",
		"headers cut off":          "GET / HTTP/1.1\r\nHost: x\r\n",
		"non-numeric length":       "POST / HTTP/1.1\r\ncontent-length: abc\r\n\r\n",
		"body shorter than length": "POST / HTTP/1.1\r\ncontent-length: 10\r\n\r\nabc",
	}
	for name, raw := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := parseRaw(t, raw); err == nil {
				t.Fatalf("expected an error for %q", raw)
			}
		})
	}
}
