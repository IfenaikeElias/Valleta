package tests

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"errors"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/IfenaikeElias/Valleta/server"
)

// writeTestCert creates a self-signed certificate for 127.0.0.1, writes the
// PEM cert and key files, and returns their paths plus a pool trusting it.
func writeTestCert(t *testing.T) (certFile, keyFile string, pool *x509.CertPool) {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "valleta test"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	certFile, keyFile = filepath.Join(dir, "cert.pem"), filepath.Join(dir, "key.pem")
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	if err := os.WriteFile(certFile, certPEM, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(keyFile, pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}), 0o600); err != nil {
		t.Fatal(err)
	}
	pool = x509.NewCertPool()
	pool.AppendCertsFromPEM(certPEM)
	return certFile, keyFile, pool
}

// startTLSServer runs Serve on a TLS listener on a random port.
func startTLSServer(t *testing.T) (addr string, pool *x509.CertPool) {
	t.Helper()
	certFile, keyFile, pool := writeTestCert(t)
	s := &server.Server{Router: server.Routes}
	s.ListenforTLSConn("127.0.0.1:0", certFile, keyFile)
	done := make(chan struct{})
	go func() {
		s.Serve()
		close(done)
	}()
	t.Cleanup(func() {
		s.CloseConn()
		<-done
	})
	return s.Listener.Addr().String(), pool
}

func dialTLS(t *testing.T, addr string, cfg *tls.Config) (*tls.Conn, *bufio.Reader) {
	t.Helper()
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", addr, cfg)
	if err != nil {
		t.Fatalf("TLS dial: %v", err)
	}
	c.SetDeadline(time.Now().Add(3 * time.Second))
	t.Cleanup(func() { c.Close() })
	return c, bufio.NewReader(c)
}

func TestTLS_ServesRequestsOverHTTPS(t *testing.T) {
	addr, pool := startTLSServer(t)
	c, br := dialTLS(t, addr, &tls.Config{RootCAs: pool})

	// keep-alive works over TLS too: two requests, one connection
	for _, msg := range []string{"one", "two"} {
		fmt.Fprintf(c, "GET /echo/%s HTTP/1.1\r\nHost: x\r\n\r\n", msg)
		if r := readResponse(t, br); r.StatusCode != 200 || r.Text != msg {
			t.Fatalf("got %d %q, want 200 %q", r.StatusCode, r.Text, msg)
		}
	}
	if v := c.ConnectionState().Version; v < tls.VersionTLS12 {
		t.Fatalf("negotiated TLS version %x, want >= 1.2", v)
	}
}

func TestTLS_RejectsOldTLSVersions(t *testing.T) {
	addr, pool := startTLSServer(t)
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", addr, &tls.Config{
		RootCAs:    pool,
		MinVersion: tls.VersionTLS10,
		MaxVersion: tls.VersionTLS11,
	})
	if err == nil {
		c.Close()
		t.Fatal("TLS 1.1 handshake succeeded, want it refused")
	}
}

// A plain-HTTP client hitting the TLS port must not get an HTTP answer
// (nothing is ever sent unencrypted), and the server must keep running.
func TestTLS_PlainHTTPGetsNoResponse(t *testing.T) {
	addr, pool := startTLSServer(t)

	c, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprint(c, "GET / HTTP/1.1\r\nHost: x\r\n\r\n")
	buf := make([]byte, 64)
	n, _ := c.Read(buf)
	if strings.HasPrefix(string(buf[:n]), "HTTP/") {
		t.Fatalf("got a plaintext HTTP response: %q", buf[:n])
	}

	// the bad client did not take the server down
	tc, br := dialTLS(t, addr, &tls.Config{RootCAs: pool})
	fmt.Fprint(tc, "GET / HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if r := readResponse(t, br); r.StatusCode != 200 {
		t.Fatalf("after plain-HTTP client: status = %d, want 200", r.StatusCode)
	}
}

func TestTLS_UntrustedCertificateRefusedByClient(t *testing.T) {
	addr, _ := startTLSServer(t)
	// default config trusts only system CAs, not our self-signed cert
	c, err := tls.DialWithDialer(&net.Dialer{Timeout: 2 * time.Second}, "tcp", addr, &tls.Config{})
	if err == nil {
		c.Close()
		t.Fatal("client accepted an untrusted certificate")
	}
}

// StartTLS is the one-call HTTPS entry point: bind, enable TLS, serve.
func TestStartTLS_ListensAndServes(t *testing.T) {
	certFile, keyFile, pool := writeTestCert(t)
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	go (&server.Server{Router: server.Routes}).StartTLS(addr, certFile, keyFile)

	cfg := &tls.Config{RootCAs: pool}
	var c *tls.Conn
	deadline := time.Now().Add(2 * time.Second)
	for {
		if c, err = tls.Dial("tcp", addr, cfg); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("StartTLS never served on %s: %v", addr, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	fmt.Fprint(c, "GET /echo/secure HTTP/1.1\r\nHost: x\r\nConnection: close\r\n\r\n")
	if r := readResponse(t, bufio.NewReader(c)); r.StatusCode != 200 || r.Text != "secure" {
		t.Fatalf("got %d %q, want 200 \"secure\"", r.StatusCode, r.Text)
	}
}

// A missing or broken cert must stop startup, like a failed bind does.
// ListenforTLSConn exits the process, so run it in a child.
func TestListenforTLSConn_ExitsOnBadCertificate(t *testing.T) {
	if os.Getenv("VALLETA_TLS_CHILD") == "1" {
		(&server.Server{}).ListenforTLSConn("127.0.0.1:0", os.Getenv("VALLETA_CERT"), os.Getenv("VALLETA_KEY"))
		os.Exit(0)
	}

	certFile, _, _ := writeTestCert(t)
	garbage := filepath.Join(t.TempDir(), "garbage.pem")
	os.WriteFile(garbage, []byte("not a pem file"), 0o600)

	for name, files := range map[string][2]string{
		"missing files":        {"/nonexistent/cert.pem", "/nonexistent/key.pem"},
		"key is not PEM":       {certFile, garbage},
		"cert used as the key": {certFile, certFile},
	} {
		t.Run(name, func(t *testing.T) {
			cmd := exec.Command(os.Args[0], "-test.run=^TestListenforTLSConn_ExitsOnBadCertificate$")
			cmd.Env = append(os.Environ(), "VALLETA_TLS_CHILD=1", "VALLETA_CERT="+files[0], "VALLETA_KEY="+files[1])
			out, err := cmd.CombinedOutput()
			var ee *exec.ExitError
			if !errors.As(err, &ee) || ee.ExitCode() != 1 {
				t.Fatalf("expected exit code 1, got %v\n%s", err, out)
			}
			if !strings.Contains(string(out), "server: failed to load TLS certificate") {
				t.Fatalf("missing error message:\n%s", out)
			}
		})
	}
}
