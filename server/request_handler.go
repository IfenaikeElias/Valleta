package server

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

var ErrBadRequest = errors.New("bad request")

type HTTP_Request struct {
    Method      string
    URLPath     string
    HTTPVersion string
    HeaderMap   map[string]string // all keys stored lowercase
    Body        []byte
}

// ParseRequest reads a single HTTP/1.x request from br. Callers must reuse
// one reader per connection: it may buffer bytes of the next request.
func ParseRequest(br *bufio.Reader) (*HTTP_Request, error) {
    req := &HTTP_Request{HeaderMap: make(map[string]string, 16)}


    line, err := br.ReadString('\n')
    if err != nil {
        return nil, err
    }
    line = strings.TrimRight(line, "\r\n")
    parts := strings.Fields(line)
    // TODO: catch a malformed request and write 400 Back to client, currently parse request
    // cannot do this becuase its job is jsut to parse the request and returns req so server routes 
    // the request to the right handler.
    // request line 
    if len(parts) != 3 {
        return nil, fmt.Errorf("%w: malformed request line %q", ErrBadRequest, line)
    }
    req.Method, req.URLPath, req.HTTPVersion = parts[0], parts[1], parts[2]

    //  headers 
    for {
        line, err = br.ReadString('\n')
        if err != nil {
            return nil, err
        }
        if line == "\r\n" { // blank line indicates body starts
            break
        }
        kv := strings.SplitN(line, ":", 2)
        if len(kv) != 2 {
            return nil, fmt.Errorf("%w: malformed header %q", ErrBadRequest, line)
        }
        // header names are case-insensitive (RFC 9110), so normalise them
        key := strings.ToLower(strings.TrimSpace(kv[0]))
        val := strings.TrimSpace(kv[1])
        req.HeaderMap[key] = val
    }

    // body 
    if cl_str, ok := req.HeaderMap["content-length"]; ok {
        cl, err := strconv.Atoi(cl_str)
        if err != nil {
            return nil, fmt.Errorf("%w: invalid Content-Length: %w", ErrBadRequest, err)
        }
        // reject before allocating: a negative or huge length would panic or OOM
        if cl < 0 || cl > MaxBodySize {
            return nil, fmt.Errorf("%w, Content-Length %d out of range (max %d)", ErrBadRequest, cl, MaxBodySize)
        }
        req.Body = make([]byte, cl)
        if _, err := io.ReadFull(br, req.Body); err != nil {
            return nil, err
        }
    }

    return req, nil
}

