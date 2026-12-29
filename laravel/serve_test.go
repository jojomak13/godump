package laravel_test

import (
	"bufio"
	"context"
	"net"
	"os"
	"strings"
	"testing"
	"time"

	godump "github.com/jojomak13/godump"
	"github.com/jojomak13/godump/server"
	"go.laravel.com/laraveltest"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// newPipe is os.Pipe with an error signature for the helper above.
func newPipe() (*os.File, *os.File, error) { return os.Pipe() }

// TestServerReceivesFramesFromRequests proves the whole chain end to end:
// handler dumps → middleware flush → wire frame → dump server renders.
func TestServerReceivesFramesFromRequests(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })

	pr, pw, err := newPipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { pr.Close(); pw.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = server.Serve(ctx, ln, pw) }()

	client := newApp(t, func(route *routing.Router) {
		route.Get("/dump", func(r *web.Request) *web.Response {
			godump.Dump(r, "over-the-wire")
			return web.HTML("<html><body>done</body></html>")
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": ln.Addr().String()})

	client.Get("/dump").AssertOK()

	sc := bufio.NewScanner(pr)
	got := drainFor(sc, 2*time.Second)
	if !strings.Contains(got, "over-the-wire") {
		t.Errorf("frame never reached the server:\n%s", got)
	}
}

// drainFor reads lines for the given duration (the writer stays open).
func drainFor(sc *bufio.Scanner, wait time.Duration) string {
	lines := make(chan string, 64)
	go func() {
		for sc.Scan() {
			lines <- sc.Text()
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
	return sb.String()
}

// TestServeCommand runs godump:serve and stops it with a simulated signal.
func TestServeCommand(t *testing.T) {
	// Claim an ephemeral port, then free it for the command to bind.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	client := newApp(t, func(route *routing.Router) {
		route.Get("/health", func(r *web.Request) *web.Response {
			return web.Text("ok")
		})
	}, map[string]string{
		"GODUMP_ENABLED": "true",
		"GODUMP_SERVER":  addr,
	})

	res := client.Command("godump:serve", laraveltest.Signal(os.Interrupt))
	res.AssertSuccessful()
	res.AssertErrorOutputContains("listening")
}
