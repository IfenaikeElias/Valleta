package main

import (
	"bufio"
	"crypto/subtle"
	"flag"
	"fmt"
	"os"
	"strings"

	"github.com/IfenaikeElias/Valleta/server"
)

var directoryFlag = flag.String("directory", "", "Path to file directory")
var envFileFlag = flag.String("env", ".env", "Path to a KEY=VALUE file to load (skipped if missing)")
var tlsCertFlag = flag.String("tls-cert", "", "Path to a PEM certificate; with --tls-key, serves HTTPS")
var tlsKeyFlag = flag.String("tls-key", "", "Path to the PEM private key for --tls-cert")
var addrFlag = flag.String("addr", ":8080", "Address to listen on")

// Think about main as a script that just runs our server
// a user can import the serveral parts of the server to use this HTTP server as a library
func main() {

    flag.Parse()

    if err := loadEnvFile(*envFileFlag); err != nil {
        fmt.Fprintln(os.Stderr, "Failed to load env file:", err)
        os.Exit(1)
    }

    // credentials for Basic auth on /files; if unset, the validator below
    // rejects every login and /files answers 401
    user, pass := os.Getenv("VALLETA_USER"), os.Getenv("VALLETA_PASS")

    srv := server.Server{
        Router:    server.Routes,
        Directory: *directoryFlag,
    }
    defer srv.CloseConn()

    // set wrap the /files endpoint with auth so when we call it auth is done first
    srv.Router["/files"] = server.BasicAuthHandler{
        Next: server.FileHandler{},
        Validator: func(username string, password string) bool {
            // nothing configured: otherwise empty credentials ("curl -u :")
            // would match the empty user/pass and get in
            if user == "" || pass == "" {
                return false
            }
            // constant-time compare, and check both before deciding,
            // so response timing doesn't reveal how much of a guess was right
            userOK := subtle.ConstantTimeCompare([]byte(username), []byte(user))
            passOK := subtle.ConstantTimeCompare([]byte(password), []byte(pass))
            return userOK&passOK == 1
        },
    }

    switch {
    case *tlsCertFlag != "" && *tlsKeyFlag != "":
        srv.StartTLS(*addrFlag, *tlsCertFlag, *tlsKeyFlag)
    case *tlsCertFlag != "" || *tlsKeyFlag != "":
        // only one given: stop rather than silently fall back to plain HTTP
        fmt.Fprintln(os.Stderr, "--tls-cert and --tls-key must be given together")
        os.Exit(1)
    default:
        srv.Start(*addrFlag)
    }
}

// loadEnvFile sets each KEY=VALUE line of path as an environment variable.
// A missing file is not an error. Variables already set in the environment
// win, so `VALLETA_PASS=x ./valleta` overrides the file. Blank lines and
// lines starting with # are skipped; values may be wrapped in quotes.
func loadEnvFile(path string) error {
    f, err := os.Open(path)
    if os.IsNotExist(err) {
        return nil
    }
    if err != nil {
        return err
    }
    defer f.Close()

    sc := bufio.NewScanner(f)
    for n := 1; sc.Scan(); n++ {
        line := strings.TrimSpace(sc.Text())
        if line == "" || strings.HasPrefix(line, "#") {
            continue
        }
        key, val, ok := strings.Cut(line, "=")
        key = strings.TrimSpace(key)
        if !ok || key == "" {
            return fmt.Errorf("%s:%d: expected KEY=VALUE", path, n)
        }
        val = strings.TrimSpace(val)
        if len(val) >= 2 && (val[0] == '"' || val[0] == '\'') && val[len(val)-1] == val[0] {
            val = val[1 : len(val)-1]
        }
        if _, set := os.LookupEnv(key); !set {
            os.Setenv(key, val)
        }
    }
    return sc.Err()
}
