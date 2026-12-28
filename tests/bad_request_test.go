package tests

import (
	"errors"
	"fmt"
	"io"
	"testing"
	"github.com/IfenaikeElias/Valleta/server"
)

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
