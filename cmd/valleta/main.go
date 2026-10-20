package main

import (
	"flag"
	"fmt"

	"valleta/server"
)

var directoryFlag = flag.String("directory", "", "Path to file directory")

func main() {
    flag.Parse()

    srv := server.Server{
        Router:    server.Routes,
        Directory: *directoryFlag,
    }
    defer srv.CloseConn()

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
