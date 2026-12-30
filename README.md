# Valleta

This project is an **experimental HTTP/1.1 server library for Go**, It is written from
scratch and depends on raw TCP sockets. It doesn't use the `net/http` library. All features including request parsing, routing to handlers, keep-alive connnection, gzip compression, Basic auth and TLS are all implemented using the Go standard libary in this repository.

> Valleta currently works and it is a tested server, but its API may still
> change and as it is not ready for production and extreme traffic. Do not use it for production
> services, please use Go's `net/http`.
> Claude code was also used to search for vulnerability issues and address some fix that I didn't catch while writing this by hand! 


---

## Contents
- [Why did I start this project](#why-did-i-start-this-project)
- [Features](#features)
- [Getting started](#getting-started)
- [Running the bundled server](#running-the-bundled-server)
- [Building your own app](#building-your-own-app)
  - [Example 1: Hello world](#example-1-hello-world)
  - [Example 2: A guestbook API](#example-2-a-guestbook-api)
  - [Example 3: Login to read messages from the Guestbook](#example-3-login-to-read-messages-from-the-guestbook)
  - [Serving over HTTPS](#serving-over-https)
- [Library reference](#library-reference)
- [Performance](#performance)
- [Limitations](#limitations)
- [Project structure](#project-structure)
- [Running the tests](#running-the-tests)

---

## Why did I start this project
This project originally started as a code crafters challenge but my curiosity has made me attempt to grow the server program into a usuable library where users can define new endpoints and use the server features to write scalable APIs for their applications.

You can use it to:

- **Build small services**: JSON APIs, file storage, internal tools, with a small API.
- **Experiment with HTTP itself**: study how parsing, routing or connection
  handling works and see the effect immediately, backed by a test suite.

## Features

- **HTTP/1.1 parsing.** Valleta's parser handles request line, case-insensitive headers, body, and query parameters (`?key=value`).
- **Routing by path prefix.** Each route is a type that implements one method, `Respond`. A user can add a custom route to an endpoint by following the examples below, the new endpoint has to follow an interface which is also shown in examples section.
- **Persistent connections.** Valleta uses HTTP/1.1 keep-alive by default, but it also supports `Connection: close` honoured, and idle connections closed after 5 seconds.
- **Gzip compression.** Valleta usses this when the client sends `Accept-Encoding: gzip`.
- **Basic authentication.** This is implemented as a wrapper that protects any route, with your own credential check (for example, a database lookup).
- **HTTPS.** TLS 1.2+ with Go's `crypto/tls`. To start a server using an encrypted connection  you can also find an example in the exam0ple section.
- **Built-in routes** includes `/` (root), `/echo/<text>`, and `/files/<name>` for uploading and downloading files from a directory.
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
`.env.example`), or as environment variables to test that endpoint.:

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

A Valleta app has 3 pieces:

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
		// fall back if name parameter was noit set in the request url.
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
		// Add your custom endpoint you defined above
		Router: map[string]server.Handler{
			"/hello": HelloHandler{},
		},
	}
	// Start the server on port 8080, Note this starts the server without TLS encryption to use HTTPS
	// user StartTLS(<port>)
	srv.Start(":8080")
}
```

```sh
curl localhost:8080/hello              # hello, world
curl "localhost:8080/hello?name=Ada"   # hello, Ada
```

### Example 2: A guestbook API

A small JSON API, `GET /messages` lists the messages kept in memory and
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

### Example 3: Login to read messages from the Guestbook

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

### Serving over HTTPS

Any of the examples can serve HTTPS by replacing `Start` with `StartTLS` and give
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
own machine** as without it, passwords travel across the network and can be reada by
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

The load tests use [oha](https://github.com/hatoo/oha). Each run sends a fixed
number of requests (10k or 100k) to `/echo/hello` from a set number of
simultaneous users, from 1 to 1,000. Every combination ran 3 times and the
charts show the median. Client and server ran on the same 16-core Linux
machine, so they compete for CPU: read the numbers as relative, not absolute.
No request failed in any run.

- **Median latency (p50)** is how long a typical request takes: half of all
  requests were faster than this.
- **Tail latency (p99)** is how long the slowest requests take: 99% of requests
  were faster than this, so it's what the unluckiest 1 in 100 users sees.

### Where Valleta saturates

![Requests per second at each concurrency level, 100k requests per run](images/benchmark/throughput.png)

Throughput (requests per second) shows where the server reaches its limit:

| requests per run | peak throughput | reached at | at 1,000 users |
|---|---|---|---|
| 10k | ~250k req/s | 100 users | ~165k req/s |
| 100k | ~430k req/s | 500 users | ~389k req/s |

Past the peak, adding users no longer adds throughput: requests start waiting
their turn, which is why latency climbs fastest at the right of each chart
below.

### Error rate

![Error rate for every combination of requests per run and concurrent users](images/benchmark/error_rate.png)

Each cell is one combination of requests per run and concurrent users, and
shows the share of requests that failed: connection errors, timeouts or a
non-2xx response. Every cell is **0%**, so no request failed in any run.

### 10k requests per run

![Median latency vs concurrent users, 10k requests per run](images/benchmark/median_latency_10k.png)

A typical request takes about **0.06 ms** with up to 10 users, and stays under
**1 ms** up to 250 users. At 1,000 users it rises to about **3.2 ms** as requests
start queueing for CPU time.

![Tail latency vs concurrent users, 10k requests per run](images/benchmark/tail_latency_10k.png)

The slowest 1% grow much faster than the median: under **1.5 ms** up to 50
users, then about **9 ms** at 500 users and **20 ms** at 1,000. This is the
noisiest number in the benchmark: with only 10k requests shared by 1,000 users,
each connection serves about 10 requests, so the burst of connections opening
at the start can swing it noticeably from run to run.

### 100k requests per run

![Median latency vs concurrent users, 100k requests per run](images/benchmark/median_latency_100k.png)

Longer runs show the server's steady state. The median stays under **1 ms** up
to 500 users and reaches about **1.7 ms** at 1,000, about half the 10k-run figure.

![Tail latency vs concurrent users, 100k requests per run](images/benchmark/tail_latency_100k.png)

Tail latency stays under **8 ms** up to 500 users and reaches about **18 ms** at
1,000 users. With connections opened once and then reused, the slowest
requests stay steadier than in the shorter 10k runs.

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
