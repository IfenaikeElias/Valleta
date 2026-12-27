package server

import (
	"net"
	"strings"
	"time"
    "strconv"
)

// write function to send response (generalize for different type of responses )
// implement different route handlers

// HTTP_Response is everything SendResponse writes. Zero values mean
// "use the default" or "omit", so set only the fields you need.
type HTTP_Response struct {
    Status          string // e.g. "200 OK"; "HTTP/1.1 " is added for you
    Body            string
    Connection      string // "" -> "keep-alive"
    ContentType     string // "" -> header omitted
    ContentEncoding string // only "gzip" is sent; anything else is dropped
}

// Processing response
func BuildResponseHeader(hres HTTP_Response) []byte {
    var b strings.Builder
    b.Grow(256)

    b.WriteString("HTTP/1.1 ")
    b.WriteString(hres.Status)
    b.WriteString("\r\n")
    connectionType := hres.Connection
    if connectionType == "" {
        connectionType = "keep-alive"
    }
    b.WriteString("Connection: ")
    b.WriteString(connectionType)
    b.WriteString("\r\n")

    if hres.ContentType != "" {
        b.WriteString("Content-Type: ")
        b.WriteString(hres.ContentType)
        b.WriteString("\r\n")
    }

    // we are only supporting gzip compression for encoding
    if hres.ContentEncoding == "gzip" {
        b.WriteString("Content-Encoding: gzip\r\n")
    }

    // a 401 must tell the client how to authenticate (RFC 9110 §11.6.1);
    // Basic is the only scheme we support, so it is hardcoded here
    if strings.HasPrefix(hres.Status, "401") {
        b.WriteString("WWW-Authenticate: Basic realm=\"valleta\"\r\n")
    }
    bodyLen := len(hres.Body)
    b.WriteString("Content-Length: ")
    b.WriteString(strconv.Itoa(bodyLen))
    b.WriteString("\r\n")

    b.WriteString("Date: ")
    b.WriteString(time.Now().UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT"))
    b.WriteString("\r\n")

    b.WriteString("Server: ")
    b.WriteString(ServerName)
    b.WriteString("\r\n\r\n")

    return []byte(b.String())
}

func (s *Server) SendResponse(conn net.Conn, hres HTTP_Response) {
    headerBytes := BuildResponseHeader(hres)
    conn.Write(append(headerBytes, hres.Body...))
    if strings.ToLower(hres.Connection) == "close" {
        conn.Close()
    }
}
