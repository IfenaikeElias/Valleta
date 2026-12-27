package tests

import (
	"github.com/IfenaikeElias/Valleta/server"

	"fmt"
	"strings"
	"sync"
	"testing"
)

func TestCompressResponsebody_RoundTrip(t *testing.T) {
	in := "hello, anyone home!!!"
	if got := gunzip(t, server.CompressResponsebody(in)); got != in {
		t.Fatalf("round trip = %q, want %q", got, in)
	}
}

func TestCompressResponsebody_Empty(t *testing.T) {
	if got := gunzip(t, server.CompressResponsebody("")); got != "" {
		t.Fatalf("round trip = %q, want empty", got)
	}
}

func TestCompressResponsebody_ShrinksRepetitiveData(t *testing.T) {
	in := strings.Repeat("valleta ", 10_000)
	out := server.CompressResponsebody(in)
	if len(out) >= len(in) {
		t.Fatalf("compressed %d bytes into %d", len(in), len(out))
	}
	if gunzip(t, out) != in {
		t.Fatal("large round trip mismatch")
	}
}

// The writer pool must not leak state between concurrent callers.
func TestCompressResponsebody_ConcurrentUse(t *testing.T) {
	var wg sync.WaitGroup
	errs := make(chan string, 100)
	for i := 0; i < 100; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			in := fmt.Sprintf("payload-%d-%s", i, strings.Repeat("x", i))
			if got := gunzip(t, server.CompressResponsebody(in)); got != in {
				errs <- fmt.Sprintf("goroutine %d: got %q", i, got)
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}
