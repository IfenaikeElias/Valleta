package server


import (
	"bufio"
	"fmt"
	"net"
	"os"
	"strings"
)

const CRLF = "\r\n"
const ServerName = "myGoHTTP/1.0"

// MaxBodySize caps the Content-Length a request may declare.
const MaxBodySize = 10 << 20 // 10 MB


type Server struct {
    Listener  net.Listener
    Router    map[string]Handler
    Directory string
}

func (s *Server) ListenforConn(addr string) {
    ln, err := net.Listen("tcp", addr)
    if err != nil {
        fmt.Println("Failed to bind to", addr, "--", err)
        os.Exit(1)
    }
    s.Listener = ln
    fmt.Println("Listening on", addr)
}

func (s *Server) AcceptConn() (net.Conn, error) {
    return s.Listener.Accept()
}

func (s *Server) CloseConn() {
    if s.Listener != nil {
        _ = s.Listener.Close()
    }
}

// HandleConn serves requests on c until the client stops asking for keep-alive.
func (s *Server) HandleConn(c net.Conn) {
    br := bufio.NewReader(c)
    for {
        req, err := ParseRequest(br)
        if err != nil {
            // client closed connection or parse error
            return
        }

        s.Route(c, req)

        // close if either side does not want keep-alive
        connHeader := strings.ToLower(req.HeaderMap["connection"])
        if connHeader != "keep-alive" {
            return
        }
    }
}
