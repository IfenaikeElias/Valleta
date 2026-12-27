package main

import (
	"crypto/subtle"
	"flag"
	"fmt"

	"github.com/IfenaikeElias/Valleta/server"
)

var directoryFlag = flag.String("directory", "", "Path to file directory")

// Think about main as a script that just runs our server 
// a user can import the serveral parts of the server to use this HTTP server as a library
func main() {

    flag.Parse()

    srv := server.Server{
        Router:    server.Routes,
        Directory: *directoryFlag,
    }
    defer srv.CloseConn()

    // set wrap the /files endpoint with auth so when we call it auth is done first 
    srv.Router["/files"] = server.BasicAuthHandler{
        Next: server.FileHandler{},
        Validator: func(username string, password string) bool {
            // hardcode your user name or your script that configures this server will fetch the user name from a db and set it here
            // constant-time compare, and check both before deciding,
            // so response timing doesn't reveal how much of a guess was right
            userOK := subtle.ConstantTimeCompare([]byte(username), []byte("UserX"))
            passOK := subtle.ConstantTimeCompare([]byte(password), []byte("UserXPassword"))
            return userOK&passOK == 1
        },
    }

    srv.ListenforConn(":8080")

    for {
        conn, err := srv.AcceptConn()
        if err != nil {
            fmt.Println("Failed to accept connection:", err)
            continue
        }

        go srv.HandleConn(conn)
    }
}
