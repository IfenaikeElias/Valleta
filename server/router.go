package server

import (
	"fmt"
	"net"
	"os"
	"strings"
    "sync"
)


func (s *Server) Route(conn net.Conn, req *HTTP_Request) {
    // fast path: root
    if req.URLPath == "/" {
        if h, ok := s.Router["/"]; ok {
            h.Respond(conn, req, s)
            return
        }
    }

    // peel first segment without allocating a slice for every component
    trimmed := strings.TrimPrefix(req.URLPath, "/")
    end := strings.IndexByte(trimmed, '/')
    if end == -1 {
        end = len(trimmed)
    }
    route_key := "/" + trimmed[:end]

    if handler, ok := s.Router[route_key]; ok {
        fmt.Println("Accepted connection from", conn.RemoteAddr())
        handler.Respond(conn, req, s)
        return
    }

    //  404 fallback 
    // Cache the not‑found page in memory so we don’t hit the filesystem
    // on every unknown route. A real server might embed the asset with
    // go:embed, but we’ll keep it simple with a package‑level var.
    not_found_once.Do(func() {
        data, err := os.ReadFile("web/Pagenotfound.html")
        if err != nil {
            not_found_page = []byte("<h1>404 page not found</h1>")
            return
        }
        not_found_page = data
    })

    body, encoding := CompressIfAllowed(req, not_found_page)
    s.SendResponse(conn, HTTP_Response{Status: "404 Not Found", Body: body, Connection: DefaultConnection(req), ContentType: "text/html", ContentEncoding: encoding})
}

var (
    not_found_page []byte
    not_found_once sync.Once
)