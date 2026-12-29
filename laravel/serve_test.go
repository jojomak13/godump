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

// TestDumpStaysOutOfThePageWhenServerRunning: a live server takes the
// dumps, and the handler's own answer is served unchanged — print first
// in the terminal, then the clean response.
func TestDumpStaysOutOfThePageWhenServerRunning(t *testing.T) {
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
		route.Get("/page", func(r *web.Request) *web.Response {
			godump.Dump(r, "clean-page-value")
			return web.HTML("<html><body>done</body></html>")
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": ln.Addr().String()})

	res := client.Get("/page").AssertOK()
	if strings.Contains(res.Body, "godump") {
		t.Errorf("page carries an injection a live server took over:\n%s", res.Body)
	}
	if !strings.Contains(res.Body, "done") {
		t.Errorf("handler content lost:\n%s", res.Body)
	}

	got := drainFor(bufio.NewScanner(pr), 2*time.Second)
	if !strings.Contains(got, "clean-page-value") {
		t.Errorf("frame never reached the server:\n%s", got)
	}
}

// TestDDGoesToTheDumpServer: with a live godump:serve, the die's dumps
// land in its terminal and the browser gets an empty answer; the styled
// page stays the fallback for when nothing is listening.
func TestDDGoesToTheDumpServer(t *testing.T) {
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
		route.Get("/dd", func(r *web.Request) *web.Response {
			godump.DD(r, "dd-served")
			return nil
		})
	}, map[string]string{"GODUMP_ENABLED": "true", "GODUMP_SERVER": ln.Addr().String()})

	res := client.Get("/dd").AssertOK()
	if res.Body != "" {
		t.Errorf("DD answered %q with a live dump server, want empty:\n%.300s", res.Body, res.Body)
	}

	got := drainFor(bufio.NewScanner(pr), 2*time.Second)
	if !strings.Contains(got, "dd-served") {
		t.Errorf("frame never reached the server:\n%s", got)
	}
}
