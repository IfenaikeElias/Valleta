package server

import (
	"bufio"
	"crypto/tls"
	"errors"
	"fmt"
	"log"
	"net"
	"os"
	"time"
    "runtime/debug"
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

// ListenforTLSConn is ListenforConn for HTTPS: connections accepted on
// s.Listener are TLS-encrypted using the PEM certificate and key files.
// Like ListenforConn, it exits the process if it cannot start.
func (s *Server) ListenforTLSConn(addr, certFile, keyFile string) {
    // load before binding, so a bad cert never leaves a port half-open
    cert, err := tls.LoadX509KeyPair(certFile, keyFile)
    if err != nil {
        fmt.Println("Failed to load TLS certificate --", err)
        os.Exit(1)
    }
    s.ListenforConn(addr)
    s.Listener = tls.NewListener(s.Listener, &tls.Config{
        Certificates: []tls.Certificate{cert},
        MinVersion:   tls.VersionTLS12, // TLS 1.0/1.1 are deprecated (RFC 8996)
    })
    fmt.Println("TLS enabled on", addr)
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
    // recover and log panics that may happen from endpoints
    defer func() {
        if v := recover(); v !=  nil {
            log.Printf("server: %s experienced a panic: %v\n%s", c.RemoteAddr(), v, debug.Stack())
        }
    }()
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
            // check the specific error first: ErrHeaderTooLarge also matches ErrBadRequest
            switch {
            case errors.Is(err, ErrHeaderTooLarge):
                s.SendResponse(c, HTTP_Response{Status: "431 Request Header Fields Too Large", Body: "request headers too large", Connection: "close"})
            case errors.Is(err, ErrBadRequest):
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

// Start listens on addr and serves connections until the listener is closed.
// It is the one call a library user needs: srv.Start(":8080").
func (s *Server) Start(addr string) {
    s.ListenforConn(addr)
    s.Serve()
}

// StartTLS is Start over HTTPS: srv.StartTLS(":8443", "cert.pem", "key.pem").
func (s *Server) StartTLS(addr, certFile, keyFile string) {
    s.ListenforTLSConn(addr, certFile, keyFile)
    s.Serve()
}

// Serve accepts connections on an already-open Listener and handles each in
// its own goroutine. It returns once the listener is closed (CloseConn).
func (s *Server) Serve() {
    for {
        conn, err := s.AcceptConn()
        if err != nil {
            // closed listener: every further Accept fails at once, so stop
            if errors.Is(err, net.ErrClosed) {
                return
            }
            fmt.Println("Failed to accept connection:", err)
            continue
        }

        go s.HandleConn(conn)
    }
}
