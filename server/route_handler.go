package server

import (
	"encoding/base64"
	"io"
	"mime"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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

type BasicAuthHandler struct {
    Next Handler;
    Validator func(string, string) bool 
}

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


func (b BasicAuthHandler) Respond(conn net.Conn, req *HTTP_Request, s *Server) {    
    // fetch the password and username from the HTTP_Request struct 
    // did they send auth ?
    if req.HeaderMap["authorization"] == "" {
        s.SendResponse(conn, HTTP_Response{Status: "401 Unauthorized", Body: "credentials were not specified", Connection: DefaultConnection(req), ContentType: "text/plain"})
        return
    }
    // strip of Basic prefix 
    scheme, encodedCreds, found := strings.Cut(req.HeaderMap["authorization"], " ")
    scheme, encodedCreds = strings.Trim(scheme, " "), strings.Trim(encodedCreds, " ")
    if !found || !strings.EqualFold(scheme, "Basic") {
        s.SendResponse(conn, HTTP_Response{Status: "401 Unauthorized", Body: "credentials not correct", Connection: DefaultConnection(req), ContentType: "text/plain"})
            return
    }

    decodedCreds, err := base64.StdEncoding.DecodeString(encodedCreds)
    if err !=  nil {
        s.SendResponse(conn, HTTP_Response{Status: "401 Unauthorized", Body: "credentials not correct", Connection: DefaultConnection(req), ContentType: "text/plain"})
            return
    }
    username, password, found := strings.Cut(string(decodedCreds), ":")
    if !found || b.Validator == nil || !b.Validator(username, password){
        s.SendResponse(conn, HTTP_Response{Status: "401 Unauthorized", Body: "credentials not correct", Connection: DefaultConnection(req), ContentType: "text/plain"})
            return
    }
    b.Next.Respond(conn, req, s)

}
func (h RootHandler) Respond(conn net.Conn, req *HTTP_Request, s *Server) {
    body, encoding := CompressIfAllowed(req, []byte("Hey This is root"))
    s.SendResponse(conn, HTTP_Response{Status: "200 OK", Body: body, Connection: DefaultConnection(req), ContentType: "text/plain", ContentEncoding: encoding})
}

func (e EchoHandler) Respond(conn net.Conn, req *HTTP_Request, s *Server) {
    // "/echo" and "/echo/" both echo nothing
    msg := strings.TrimPrefix(strings.TrimPrefix(req.URLPath, "/echo"), "/")
    msg, err := url.PathUnescape(msg)
    if err != nil {
        s.SendResponse(conn, HTTP_Response{Status: "400 Bad Request", Body: "malformed percent-encoding", Connection: DefaultConnection(req), ContentType: "text/plain"})
        return
    }
    body, encoding := CompressIfAllowed(req, []byte(msg))
    s.SendResponse(conn, HTTP_Response{Status: "200 OK", Body: body, Connection: DefaultConnection(req), ContentType: "text/plain", ContentEncoding: encoding})
}

func (f FileHandler) Respond(conn net.Conn, req *HTTP_Request, s *Server) {
    // without --directory there is nothing to serve; never fall back to the
    // working directory, where POST could overwrite the server's own files
    if s.Directory == "" {
        s.SendResponse(conn, HTTP_Response{Status: "404 Not Found", Body: "files route disabled: start the server with --directory", Connection: DefaultConnection(req), ContentType: "text/plain"})
        return
    }

    // validate prefix once and peel filename
    if !strings.HasPrefix(req.URLPath, "/files/") {
        s.SendResponse(conn, HTTP_Response{Status: "404 Not Found", Body: "invalid files route", Connection: DefaultConnection(req), ContentType: "text/plain"})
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
            s.SendResponse(conn, HTTP_Response{Status: "404 Not Found", Body: "file you requested does not exist", Connection: DefaultConnection(req), ContentType: "text/plain"})
            return
        }
        defer fh.Close()

        data, err := io.ReadAll(fh)
        if err != nil {
            s.SendResponse(conn, HTTP_Response{Status: "500 Internal Server Error", Body: "cannot read file", Connection: DefaultConnection(req), ContentType: "text/plain"})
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
            s.SendResponse(conn, HTTP_Response{Status: "200 OK", Body: string(data), Connection: DefaultConnection(req), ContentType: content_type, ContentEncoding: "gzip"})
            return
        }

        body, encoding := CompressIfAllowed(req, data)
        s.SendResponse(conn, HTTP_Response{Status: "200 OK", Body: body, Connection: DefaultConnection(req), ContentType: content_type, ContentEncoding: encoding})

    case "POST":
        // ensure directory tree exists
        if err := os.MkdirAll(filepath.Dir(file_path), 0o755); err != nil {
            s.SendResponse(conn, HTTP_Response{Status: "500 Internal Server Error", Body: "failed to create directory", Connection: DefaultConnection(req), ContentType: "text/plain"})
            return
        }
        fh, err := os.Create(file_path)
        if err != nil {
            s.SendResponse(conn, HTTP_Response{Status: "500 Internal Server Error", Body: "cannot create file", Connection: DefaultConnection(req), ContentType: "text/plain"})
            return
        }
        defer fh.Close()

        if _, err := fh.Write(req.Body); err != nil {
            s.SendResponse(conn, HTTP_Response{Status: "500 Internal Server Error", Body: "failed to write file", Connection: DefaultConnection(req), ContentType: "text/plain"})
            return
        }
        s.SendResponse(conn, HTTP_Response{Status: "201 Created", Body: "created file successfully!", Connection: DefaultConnection(req), ContentType: "text/plain"})

    default:
        s.SendResponse(conn, HTTP_Response{Status: "405 Method Not Allowed", Body: "method not allowed", Connection: DefaultConnection(req), ContentType: "text/plain"})
    }
}

