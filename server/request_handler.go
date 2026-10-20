package server

import (
	"fmt"
	"io"
	"strings"
	"bufio"
	"strconv"
)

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

    // request line 
    line, err := br.ReadString('\n')
    if err != nil {
        return nil, err
    }
    line = strings.TrimRight(line, "\r\n")
    parts := strings.Fields(line)
    if len(parts) != 3 {
        return nil, fmt.Errorf("malformed request line %q", line)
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
            return nil, fmt.Errorf("malformed header %q", line)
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
            return nil, fmt.Errorf("invalid Content-Length: %w", err)
        }
        // reject before allocating: a negative or huge length would panic or OOM
        if cl < 0 || cl > MaxBodySize {
            return nil, fmt.Errorf("Content-Length %d out of range (max %d)", cl, MaxBodySize)
        }
        req.Body = make([]byte, cl)
        if _, err := io.ReadFull(br, req.Body); err != nil {
            return nil, err
        }
    }

    return req, nil
}

