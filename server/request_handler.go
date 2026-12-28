package server

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

const MaxReadableHeaderSize = 1 << 20 // 1 MB

var ErrBadRequest = errors.New("bad request")

// ErrHeaderTooLarge wraps ErrBadRequest, so errors.Is(err, ErrBadRequest)
// still matches and HandleConn answers it like any other bad request.
var ErrHeaderTooLarge = fmt.Errorf("%w: header section exceeds %d bytes", ErrBadRequest, MaxReadableHeaderSize)

// readLine reads one line ending in '\n' and charges its length to budget.
// It reads in buffer-sized chunks and gives up as soon as the budget runs
// out, so a client cannot make us buffer a huge line before we check it
// (br.ReadString would happily grow until it finds a '\n').
func readLine(br *bufio.Reader, budget *int) (string, error) {
    var line []byte
    for {
        chunk, err := br.ReadSlice('\n')
        *budget -= len(chunk)
        if *budget < 0 {
            return "", ErrHeaderTooLarge
        }
        // chunk is only valid until the next read, so copy it out
        line = append(line, chunk...)
        if err == bufio.ErrBufferFull {
            continue // line longer than br's buffer: keep reading
        }
        if err != nil {
            return "", err
        }
        return string(line), nil
    }
}

type HTTP_Request struct {
    Method      string
    URLPath     string     // path only, query string removed: "/echo/hi"
    Params      url.Values // query parameters: "?lang=en" -> Params.Get("lang") == "en"
    HTTPVersion string
    HeaderMap   map[string]string // all keys stored lowercase
    Body        []byte
}

// ParseRequest reads a single HTTP/1.x request from br. Callers must reuse
// one reader per connection: it may buffer bytes of the next request.
func ParseRequest(br *bufio.Reader) (*HTTP_Request, error) {
    req := &HTTP_Request{HeaderMap: make(map[string]string, 16)}

    // one budget for the whole header section: request line + all headers
    headerBudget := MaxReadableHeaderSize

    line, err := readLine(br, &headerBudget)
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
    req.Method, req.HTTPVersion = parts[0], parts[2]

    // split "/path?query" so routing and handlers only ever see the path
    path, rawQuery, _ := strings.Cut(parts[1], "?")
    params, err := url.ParseQuery(rawQuery) // decodes %XX and '+'
    if err != nil {
        return nil, fmt.Errorf("%w: malformed query %q", ErrBadRequest, rawQuery)
    }
    req.URLPath, req.Params = path, params

    //  headers 
    for {
        line, err = readLine(br, &headerBudget)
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

