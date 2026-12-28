# Valleta

Valleta is an **experimental HTTP/1.1 server library for Go**, written from
scratch on raw TCP sockets. It doesn't use `net/http`: request parsing,
routing, keep-alive, gzip, Basic auth and TLS are all implemented in this
repository, using only Go's standard library.

> **Experimental.** Valleta is a working, tested server, but its API may still
> change and it hasn't been hardened for production traffic. For production
> services, use Go's `net/http`.

![Valleta serving requests](images/download.gif)

---

## Contents

- [What Valleta is for](#what-valleta-is-for)
- [Features](#features)
- [Getting started](#getting-started)
- [Running the bundled server](#running-the-bundled-server)
- [Building your own app](#building-your-own-app)
  - [Example 1: Hello world](#example-1-hello-world)
  - [Example 2: A guestbook API](#example-2-a-guestbook-api)
  - [Example 3: Public reads, logged-in posts](#example-3-public-reads-logged-in-posts)
  - [Example 4: File storage with a login](#example-4-file-storage-with-a-login)
  - [Serving over HTTPS](#serving-over-https)
- [Library reference](#library-reference)
- [Performance](#performance)
- [Limitations](#limitations)
- [Project structure](#project-structure)
- [Running the tests](#running-the-tests)

---

## What Valleta is for

Most Go servers are built on `net/http`, which hides the protocol: you never
see a request line, a header block or a keep-alive decision. Valleta takes the
opposite approach. Each part of serving HTTP is a small piece of code you can
read, change and test:

- **Reading a request** off a TCP connection: request line, headers, body, query string.
- **Routing** it to a handler.
- **Writing the response:** status line, headers, optional gzip.
- **Deciding whether the connection stays open** for the next request.

You can use it to:

- **Build small services**: JSON APIs, file storage, internal tools, with a small API.
- **Experiment with HTTP itself**: change how parsing, routing or connection
  handling works and see the effect immediately, backed by a test suite.
- **Benchmark changes**: a load-testing setup with charts is included (see [Performance](#performance)).

## Features

- **HTTP/1.1 parsing.** Request line, case-insensitive headers, `Content-Length` bodies, and query parameters (`?key=value`).
- **Routing by path prefix.** Each route is a type that implements one method, `Respond`.
- **Persistent connections.** HTTP/1.1 keep-alive by default, `Connection: close` honoured, and idle connections closed after 5 seconds.
- **Gzip compression.** Used when the client sends `Accept-Encoding: gzip`.
- **Basic authentication.** A wrapper that protects any route, with your own credential check (for example, a database lookup).
- **HTTPS.** TLS 1.2+ with Go's `crypto/tls`.
- **Built-in routes.** `/` (root), `/echo/<text>`, and `/files/<name>` for uploading and downloading files from a directory.
- **Protection against bad clients:**
  - malformed requests get `400 Bad Request`
  - headers are capped at 1 MB (`431 Request Header Fields Too Large`)
  - bodies are capped at 10 MB
  - a panicking handler is logged with its stack trace and only drops that one connection
- **No dependencies** outside the Go standard library.

---

## Getting started

### Prerequisites

- [Go](https://go.dev/dl/) 1.24 or later
- `curl` (optional) for trying out requests

### Use Valleta as a library

In your own Go module:

```sh
go get github.com/IfenaikeElias/Valleta@latest
```

```go
import "github.com/IfenaikeElias/Valleta/server"
```

Then jump to [Building your own app](#building-your-own-app).

### Work on Valleta itself

```sh
git clone https://github.com/IfenaikeElias/Valleta.git
cd Valleta
make build        # builds bin/HTTP_SERVER
make test         # runs the test suite
```

---

## Running the bundled server

`cmd/valleta` is a ready-made server with the built-in routes:

```sh
./bin/HTTP_SERVER --directory ./files
```

| Flag | Default | Meaning |
|---|---|---|
| `--addr` | `:8080` | address to listen on |
| `--directory` | *(none)* | folder served by `/files`; without it `/files` is disabled |
| `--env` | `.env` | file of `KEY=VALUE` settings to load, skipped if missing |
| `--tls-cert`, `--tls-key` | *(none)* | serve HTTPS with this certificate and key (both needed) |

`/files` is protected with Basic auth. Set the login in `.env` (copy
`.env.example`), or as environment variables:

```sh
VALLETA_USER=admin
VALLETA_PASS=change-me
```

If they aren't set, the server still starts, but every `/files` request is
refused with `401`.

Try it:

```sh
curl http://localhost:8080/                                   # Hey This is root
curl "http://localhost:8080/echo/hello%20there"               # hello there
curl -u admin:change-me --data-binary "hi" http://localhost:8080/files/note.txt   # upload
curl -u admin:change-me http://localhost:8080/files/note.txt                      # download
curl -H "Accept-Encoding: gzip" --compressed http://localhost:8080/echo/zipped    # gzip
```

---

## Building your own app

A Valleta app has three pieces:

1. **Handlers.** Any type with a `Respond(conn, req, s)` method. It reads the
   request (`req.Method`, `req.URLPath`, `req.Params`, `req.HeaderMap`,
   `req.Body`) and answers with `s.SendResponse(...)`.
2. **A route table** mapping a path to a handler. A route matches its path and
   everything below it: `"/messages"` handles `/messages`, `/messages/7` and `/messages?page=2`.
3. **A `server.Server`** that you start with `Start` (HTTP) or `StartTLS` (HTTPS).

Every example below is a complete `main.go`. Run it with `go run .` and try it
with the `curl` commands underneath.

### Example 1: Hello world

```go
package main

import (
	"net"

	"github.com/IfenaikeElias/Valleta/server"
)

type HelloHandler struct{}

func (HelloHandler) Respond(conn net.Conn, req *server.HTTP_Request, s *server.Server) {
	name := req.Params.Get("name") // /hello?name=Ada
	if name == "" {
		name = "world"
	}
	s.SendResponse(conn, server.HTTP_Response{
		Status:      "200 OK",
		Body:        "hello, " + name + "\n",
		Connection:  server.DefaultConnection(req), // keep-alive unless the client asked to close
		ContentType: "text/plain",
	})
}

func main() {
	srv := server.Server{
		Router: map[string]server.Handler{
			"/hello": HelloHandler{},
		},
	}
	srv.Start(":8080")
}
```

```sh
curl localhost:8080/hello              # hello, world
curl "localhost:8080/hello?name=Ada"   # hello, Ada
```

### Example 2: A guestbook API

A small JSON API kept in memory: `GET /messages` lists the messages and
`POST /messages` adds one.

```go
package main

import (
	"encoding/json"
	"net"
	"sync"

	"github.com/IfenaikeElias/Valleta/server"
)

type Message struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// Guestbook is shared by every connection, and each connection runs in its
// own goroutine, so access goes through the mutex.
type Guestbook struct {
	mu       sync.Mutex
	messages []Message
}

type GuestbookHandler struct{ book *Guestbook }

func (h GuestbookHandler) Respond(conn net.Conn, req *server.HTTP_Request, s *server.Server) {
	h.book.mu.Lock()
	defer h.book.mu.Unlock()

	switch req.Method {
	case "GET": // read: list every message
		body, _ := json.Marshal(h.book.messages)
		sendJSON(conn, req, s, "200 OK", string(body))

	case "POST": // create: add a message
		var m Message
		if err := json.Unmarshal(req.Body, &m); err != nil || m.Name == "" || m.Text == "" {
			sendJSON(conn, req, s, "400 Bad Request", `{"error":"send {\"name\":\"...\",\"text\":\"...\"}"}`)
			return
		}
		h.book.messages = append(h.book.messages, m)
		body, _ := json.Marshal(m)
		sendJSON(conn, req, s, "201 Created", string(body))

	default:
		sendJSON(conn, req, s, "405 Method Not Allowed", `{"error":"use GET or POST"}`)
	}
}

func sendJSON(conn net.Conn, req *server.HTTP_Request, s *server.Server, status, body string) {
	s.SendResponse(conn, server.HTTP_Response{
		Status:      status,
		Body:        body,
		Connection:  server.DefaultConnection(req),
		ContentType: "application/json",
	})
}

func main() {
	book := &Guestbook{messages: []Message{}}

	srv := server.Server{
		Router: map[string]server.Handler{
			"/messages": GuestbookHandler{book: book},
		},
	}
	srv.Start(":8080")
}
```

```sh
curl -d '{"name":"Ada","text":"Nice server!"}' localhost:8080/messages   # 201 {"name":"Ada","text":"Nice server!"}
curl localhost:8080/messages                                            # 200 [{"name":"Ada","text":"Nice server!"}]
curl -d '{"name":""}' localhost:8080/messages                           # 400 missing name or text
```

To keep messages after a restart, store them in a database instead of the
slice. The handler code stays the same.

### Example 3: Public reads, logged-in posts

Handlers can wrap other handlers. Here a small wrapper lets anyone read the
guestbook, but sends `POST` through `BasicAuthHandler` first. The login check is
a function you write, so it can look users up wherever you store them.

Add this to Example 2 (and `"crypto/subtle"` to its imports), replacing its `main`:

```go
// PostNeedsLogin lets anyone read, but sends POSTs through Auth first.
type PostNeedsLogin struct {
	Auth server.BasicAuthHandler
}

func (p PostNeedsLogin) Respond(conn net.Conn, req *server.HTTP_Request, s *server.Server) {
	if req.Method == "GET" {
		p.Auth.Next.Respond(conn, req, s) // reading skips the login
		return
	}
	p.Auth.Respond(conn, req, s)
}

// users would normally come from your database
var users = map[string]string{"alice": "s3cret"}

func checkLogin(username, password string) bool {
	want, ok := users[username]
	// constant-time compare: response timing doesn't reveal how close a guess was
	return ok && subtle.ConstantTimeCompare([]byte(password), []byte(want)) == 1
}

func main() {
	book := &Guestbook{messages: []Message{}}

	srv := server.Server{
		Router: map[string]server.Handler{
			"/messages": PostNeedsLogin{Auth: server.BasicAuthHandler{
				Next:      GuestbookHandler{book: book},
				Validator: checkLogin,
			}},
		},
	}
	srv.Start(":8080")
}
```

```sh
curl localhost:8080/messages                                                     # 200: reading is public
curl -d '{"name":"x","text":"y"}' localhost:8080/messages                        # 401: posting needs a login
curl -u alice:s3cret -d '{"name":"Alice","text":"hi"}' localhost:8080/messages   # 201
```

### Example 4: File storage with a login

The built-in `FileHandler` uploads (`POST`) and downloads (`GET`) files in
`Server.Directory`. Put `BasicAuthHandler` in front of it and you have private
file storage:

```go
package main

import (
	"crypto/subtle"

	"github.com/IfenaikeElias/Valleta/server"
)

func main() {
	srv := server.Server{
		Directory: "./uploads", // where FileHandler reads and writes
		Router: map[string]server.Handler{
			"/files": server.BasicAuthHandler{
				Next: server.FileHandler{},
				Validator: func(user, pass string) bool {
					u := subtle.ConstantTimeCompare([]byte(user), []byte("admin"))
					p := subtle.ConstantTimeCompare([]byte(pass), []byte("change-me"))
					return u&p == 1
				},
			},
		},
	}
	srv.Start(":8080")
}
```

```sh
curl -u admin:change-me --data-binary "hi there" localhost:8080/files/note.txt   # 201 upload
curl -u admin:change-me localhost:8080/files/note.txt                            # 200 hi there
curl localhost:8080/files/note.txt                                               # 401
```

### Serving over HTTPS

Any of the examples can serve HTTPS: replace `Start` with `StartTLS` and give
it a certificate and private key in PEM format.

```go
srv.StartTLS(":8443", "cert.pem", "key.pem")
```

For local testing, make a self-signed certificate:

```sh
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 30 \
  -subj /CN=localhost -addext subjectAltName=DNS:localhost,IP:127.0.0.1 \
  -keyout key.pem -out cert.pem

curl --cacert cert.pem https://localhost:8443/messages
```

`*.pem`, `*.crt` and `*.key` files are gitignored, so test certificates aren't
committed by accident. **Use HTTPS whenever Basic auth is exposed beyond your
own machine:** without it, passwords travel across the network readable by
anyone in between.

---

## Library reference

| Name | What it does |
|---|---|
| `server.Server{Router, Directory, IdleTimeout}` | the server: its route table, the folder for `FileHandler`, and how long an idle connection stays open (default 5 s) |
| `srv.Start(addr)` / `srv.StartTLS(addr, cert, key)` | listen and serve until the listener is closed |
| `srv.CloseConn()` | stop accepting connections (`Start` then returns) |
| `server.Handler` | interface with one method: `Respond(conn net.Conn, req *HTTP_Request, s *Server)` |
| `server.HTTP_Request` | `Method`, `URLPath` (path only), `Params` (query parameters), `HeaderMap` (lower-case keys), `Body` |
| `s.SendResponse(conn, server.HTTP_Response{...})` | writes a response: `Status` (e.g. `"404 Not Found"`), `Body`, `Connection`, `ContentType`, `ContentEncoding` |
| `server.DefaultConnection(req)` | `"keep-alive"` or `"close"`, whichever the client asked for |
| `server.CompressIfAllowed(req, data)` | gzips `data` if the client accepts gzip; returns the body and the encoding to send |
| `server.BasicAuthHandler{Next, Validator}` | lets a request through to `Next` only if `Validator(user, pass)` returns true |
| `server.RootHandler`, `EchoHandler`, `FileHandler` | the built-in routes; `server.Routes` maps them to `/`, `/echo` and `/files` |

Requests that don't match a route get a `404` page, read from `web/Pagenotfound.html` if it exists.

---

## Performance

The load tests use [oha](https://github.com/hatoo/oha): each run sends a fixed
number of requests to `/echo/hello` from a set number of simultaneous users.
Every combination ran 3 times and the charts show the median. Client and server
ran on the same 16-core Linux machine, so they compete for CPU, and the numbers
are best read as relative, not absolute.

### Overview

![Throughput, median latency, tail latency and error rate vs concurrent users](images/benchmark/overview.png)

- **Throughput** climbs quickly as more users connect, then levels off
  around **220–270k requests per second**.
- **Few requests per run cost throughput.** With only 1k requests (blue line),
  throughput *falls* as users increase: each connection serves just one or two
  requests, so most of the time goes into opening connections.
- **Median latency** stays under **0.1 ms** up to 10 users and reaches about
  **2.5 ms** at 1,000 users. Requests are waiting their turn for CPU, not
  failing.
- **Error rate:** no errors in any run, up to 1,000 simultaneous users.

### Latency percentiles

![p50, p90, p99 and p99.9 latency vs concurrent users](images/benchmark/latency_percentiles.png)

Each line is a slice of the slowest requests: p99 means "99% of requests were
faster than this". Up to 10 users, even the slowest 0.1% finish within a
millisecond. At 1,000 users, the median request still takes about 2.5 ms,
while the slowest 1% take about 19 ms. The gap between the lines shows how
uneven response times get under heavy load.

### Throughput by concurrency

![Requests per second at each concurrency level, 50k requests per run](images/benchmark/throughput.png)

A single user is limited by round trips: one request at a time, about 14k per
second. Ten users already give 10× that. Beyond about 50 users, throughput
stays in a narrow band, peaking at about **270k requests per second**.

---

## Limitations

Valleta is experimental. Current gaps compared with `net/http`:

- **No chunked bodies.** Request bodies need a `Content-Length` header, and chunked uploads are not supported.
- **Prefix routing only.** The router matches the first path segment only, with no path patterns such as `/users/{id}`. Handlers split the rest of the path themselves.
- **No graceful shutdown.** `CloseConn` stops new connections, but in-flight requests aren't waited for.
- **Startup failures exit the process.** If `ListenforConn` / `ListenforTLSConn` can't start, they exit instead of returning an error.
- **No HTTP/2.** Only HTTP/1.0 and 1.1 are supported.

---

## Project structure

```text
├── cmd/valleta/main.go       # the bundled server: flags, .env loading, routes
├── server/                   # the library
│   ├── server.go             # listening, TLS, accept loop, per-connection handling
│   ├── request_handler.go    # request parsing, size limits, query parameters
│   ├── router.go             # route lookup and the 404 page
│   ├── route_handler.go      # built-in handlers and BasicAuthHandler
│   ├── response.go           # building and sending responses
│   └── gzip_compressor.go    # gzip compression
├── tests/                    # test suite (package tests)
├── files/                    # sample files for /files
├── web/                      # HTML pages (404 page)
├── images/                   # README images and benchmark charts
├── .env.example              # template for the /files login
└── Makefile
```

## Running the tests

```sh
make test                # or: go test ./...
go test -race ./...      # also check for data races
```
