package server

import (
	"bufio"
	"errors"
	"fmt"
	"net"
	"os"
	"time"
)

const CRLF = "\r\n"
const ServerName = "myGoHTTP/1.0"

// MaxBodySize caps the Content-Length a request may declare.
const MaxBodySize = 10 << 20 // 10 MB


// DefaultIdleTimeout is how long a connection may sit without sending a
// request before it is closed.
const DefaultIdleTimeout = 5 * time.Second

type Server struct {
    Listener    net.Listener
    Router      map[string]Handler
    Directory   string
    IdleTimeout time.Duration // 0 means DefaultIdleTimeout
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

// HandleConn serves requests on c until the connection should close.
func (s *Server) HandleConn(c net.Conn) {
    defer c.Close()

    timeout := s.IdleTimeout
    if timeout == 0 {
        timeout = DefaultIdleTimeout
    }

    br := bufio.NewReader(c)
    for {
        // drop idle or slow clients instead of holding the socket forever
        c.SetReadDeadline(time.Now().Add(timeout))
        req, err := ParseRequest(br)
        // error coult be a mlformed request so we should write a 400 response back to the connection here if that be the case
        if err != nil {
            // client closed connection or parser error
            // TODO in order not to struggle with the other of header content sent aas arguement to SendResponse
            // we will make a header content struct.
            if errors.Is(err, ErrBadRequest) { 
                s.SendResponse(c, HTTP_Response{Status: "400 Bad Request", Body: "malformed request", Connection: "close"})
            }
            return
        }

        s.Route(c, req)

        if DefaultConnection(req) == "close" {
            return
        }
    }
}
