package server_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jojomak13/godump/cloner"
	"github.com/jojomak13/godump/server"
	"github.com/jojomak13/godump/wire"
)

// startServer runs a dump server on an ephemeral port, returning its
// address and the rendered-output pipe.
func startServer(t *testing.T) (addr string, rendered *bufio.Scanner) {
	t.Helper()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	pr, pw, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pr.Close(); pw.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)

	go func() { _ = server.Serve(ctx, ln, pw) }()

	return ln.Addr().String(), bufio.NewScanner(pr)
}

func sendFrame(t *testing.T, addr string, f wire.Frame) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write(append(b, '\n')); err != nil {
		t.Fatal(err)
	}
	// give the server a moment, then close
	time.Sleep(50 * time.Millisecond)
}

func TestRoundTrip(t *testing.T) {
	addr, rendered := startServer(t)

	nodes := []cloner.Node{
		{Kind: cloner.String, Value: "hello", Field: "greeting"},
		{Kind: cloner.Int, Value: "42", Field: "answer"},
	}
	sendFrame(t, addr, wire.Frame{
		V:       wire.Version,
		Source:  wire.Source{File: "orders/place.go", Line: 42, Fn: "orders.Place"},
		Context: map[string]string{"request_id": "req-1", "method": "GET"},
		Data:    nodes,
	})

	// Close the writer so the scanner can drain.
	// (startServer's cleanup closes both ends.)
	got := readAll(rendered, 2*time.Second)
	for _, want := range []string{
		"orders.Place",
		"orders/place.go:42",
		"request_id=req-1",
		`"hello"`,
		"42",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("rendered output missing %q:\n%s", want, got)
		}
	}
}

func TestUnknownVersionSkipped(t *testing.T) {
	addr, rendered := startServer(t)

	sendFrame(t, addr, wire.Frame{
		V:      999,
		Source: wire.Source{File: "x.go", Line: 1},
		Data:   []cloner.Node{{Kind: cloner.Int, Value: "1"}},
	})

	got := readAll(rendered, 2*time.Second)
	if !strings.Contains(got, "skipping frame version 999") {
		t.Errorf("no version skip notice:\n%s", got)
	}
}

func TestConcurrentSenders(t *testing.T) {
	addr, rendered := startServer(t)

	const senders = 8
	var wg sync.WaitGroup
	for i := 0; i < senders; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sendFrame(t, addr, wire.Frame{
				V:      wire.Version,
				Source: wire.Source{File: fmt.Sprintf("f%d.go", i), Line: i},
				Data:   []cloner.Node{{Kind: cloner.Int, Value: fmt.Sprint(i)}},
			})
		}(i)
	}
	wg.Wait()

	got := readAll(rendered, 2*time.Second)
	for i := 0; i < senders; i++ {
		want := fmt.Sprintf("f%d.go", i)
		if !strings.Contains(got, want) {
			t.Errorf("missing frame from %s:\n%.200s", want, got)
		}
	}
}

func TestDeadServerIsSilentMiss(t *testing.T) {
	// A client dialing a closed port gets an error it treats as a miss.
	err := wire.SendFrame("127.0.0.1:1", wire.Frame{V: wire.Version})
	if err == nil {
		t.Fatal("expected dial error on closed port")
	}
}

func TestMalformedFrameDoesNotKillServer(t *testing.T) {
	addr, rendered := startServer(t)

	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Write([]byte("this is not json\n")); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	conn.Close()

	// The server must still work for the next connection.
	sendFrame(t, addr, wire.Frame{
		V:      wire.Version,
		Source: wire.Source{File: "ok.go", Line: 1},
		Data:   []cloner.Node{{Kind: cloner.Int, Value: "1"}},
	})

	got := readAll(rendered, 2*time.Second)
	if !strings.Contains(got, "bad frame") {
		t.Errorf("no bad-frame notice:\n%s", got)
	}
	if !strings.Contains(got, "ok.go") {
		t.Errorf("server died after malformed frame:\n%s", got)
	}
}

// readAll collects lines from the server's output pipe for the given
// duration, then returns what it saw. One reader goroutine, no races: the
// scanner is owned by exactly one goroutine for the whole test.
func readAll(sc *bufio.Scanner, wait time.Duration) string {
	lines := make(chan string, 256)
	done := make(chan struct{})

	go func() {
		defer close(done)
		for sc.Scan() {
			select {
			case lines <- sc.Text():
			case <-time.After(100 * time.Millisecond):
			}
		}
	}()

	var sb strings.Builder
	deadline := time.After(wait)
collect:
	for {
		select {
		case line := <-lines:
			sb.WriteString(line)
			sb.WriteByte('\n')
		case <-deadline:
			break collect
		}
	}
	// drain whatever arrived meanwhile
	for {
		select {
		case line := <-lines:
			sb.WriteString(line)
			sb.WriteByte('\n')
		default:
			return sb.String()
		}
	}
}
