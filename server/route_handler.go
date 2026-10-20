package server 

import (
	"io"
	"net"
	"net/url"
	"os"
	"strings"
    "path/filepath"
    "mime"
)



// routing : given a URL path, figure out which function (handler) shoudl process it

// any struct that implements Respond is a route
// (kept identical to your interface name).
type Handler interface {
    Respond(conn net.Conn, req *HTTP_Request, s *Server)
}

type RootHandler struct{}
type EchoHandler struct{}
type FileHandler struct{}

var Routes = map[string]Handler{
    "/":      RootHandler{},
    "/echo":  EchoHandler{},
    "/files": FileHandler{},
}


// CompressIfAllowed returns a body string and the Content-Encoding value
// to be reported back to the client. It calls your existing
// CompressResponsebody helper only when the client advertises gzip support.
func CompressIfAllowed(req *HTTP_Request, raw []byte) (string, string) {
    if strings.Contains(req.HeaderMap["accept-encoding"], "gzip") {
        return CompressResponsebody(string(raw)), "gzip"
    }
    return string(raw), ""
}

// DefaultConnection decides whether the connection stays open after this
// request: "keep-alive" or "close". An explicit Connection header wins;
// otherwise HTTP/1.1 is persistent by default and HTTP/1.0 is not.
func DefaultConnection(req *HTTP_Request) string {
    for _, tok := range strings.Split(strings.ToLower(req.HeaderMap["connection"]), ",") {
        switch strings.TrimSpace(tok) {
        case "close":
            return "close"
        case "keep-alive":
            return "keep-alive"
        }
    }
    if req.HTTPVersion == "HTTP/1.0" {
        return "close"
    }
    return "keep-alive"
}

//  handlers 

func (h RootHandler) Respond(conn net.Conn, req *HTTP_Request, s *Server) {
    body, encoding := CompressIfAllowed(req, []byte("Hey This is root"))
    s.SendResponse("200 OK", conn, body, DefaultConnection(req), "text/plain", encoding)
}

func (e EchoHandler) Respond(conn net.Conn, req *HTTP_Request, s *Server) {
    // "/echo" and "/echo/" both echo nothing
    msg := strings.TrimPrefix(strings.TrimPrefix(req.URLPath, "/echo"), "/")
    msg, err := url.PathUnescape(msg)
    if err != nil {
        s.SendResponse("400 Bad Request", conn, "malformed percent-encoding", DefaultConnection(req), "text/plain", "")
        return
    }
    body, encoding := CompressIfAllowed(req, []byte(msg))
    s.SendResponse("200 OK", conn, body, DefaultConnection(req), "text/plain", encoding)
}

func (f FileHandler) Respond(conn net.Conn, req *HTTP_Request, s *Server) {
    // without --directory there is nothing to serve; never fall back to the
    // working directory, where POST could overwrite the server's own files
    if s.Directory == "" {
        s.SendResponse("404 Not Found", conn, "files route disabled: start the server with --directory", DefaultConnection(req), "text/plain", "")
        return
    }

    // validate prefix once and peel filename
    if !strings.HasPrefix(req.URLPath, "/files/") {
        s.SendResponse("404 Not Found", conn, "invalid files route", DefaultConnection(req), "text/plain", "")
        return
    }
    file_name := strings.TrimPrefix(req.URLPath, "/files/")
    // stop path-traversal attempts like /files/../../etc/passwd
    file_name = filepath.Clean("/" + file_name)[1:]
    file_path := filepath.Join(s.Directory, file_name)

    switch req.Method {
    case "GET":
        fh, err := os.Open(file_path)
        if err != nil {
            s.SendResponse("404 Not Found", conn, "file you requested does not exist", DefaultConnection(req), "text/plain", "")
            return
        }
        defer fh.Close()

        data, err := io.ReadAll(fh)
        if err != nil {
            s.SendResponse("500 Internal Server Error", conn, "cannot read file", DefaultConnection(req), "text/plain", "")
            return
        }

        ext := filepath.Ext(file_path)
        content_type := mime.TypeByExtension(ext)
        if content_type == "" {
            content_type = "application/octet-stream"
        }

        // If the file already ends with .gz, serve it with
        // Content-Encoding: gzip regardless of Accept-Encoding.
        if ext == ".gz" {
            s.SendResponse("200 OK", conn, string(data), DefaultConnection(req), content_type, "gzip")
            return
        }

        body, encoding := CompressIfAllowed(req, data)
        s.SendResponse("200 OK", conn, body, DefaultConnection(req), content_type, encoding)

    case "POST":
        // ensure directory tree exists
        if err := os.MkdirAll(filepath.Dir(file_path), 0o755); err != nil {
            s.SendResponse("500 Internal Server Error", conn, "failed to create directory", DefaultConnection(req), "text/plain", "")
            return
        }
        fh, err := os.Create(file_path)
        if err != nil {
            s.SendResponse("500 Internal Server Error", conn, "cannot create file", DefaultConnection(req), "text/plain", "")
            return
        }
        defer fh.Close()

        if _, err := fh.Write(req.Body); err != nil {
            s.SendResponse("500 Internal Server Error", conn, "failed to write file", DefaultConnection(req), "text/plain", "")
            return
        }
        s.SendResponse("201 Created", conn, "created file successfully!", DefaultConnection(req), "text/plain", "")

    default:
        s.SendResponse("405 Method Not Allowed", conn, "method not allowed", DefaultConnection(req), "text/plain", "")
    }
}

