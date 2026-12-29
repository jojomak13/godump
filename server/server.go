// Package server implements the godump dump server: a TCP listener that
// receives newline-delimited JSON frames and renders them, and the
// fail-open client that sends them. The wire format is godump's own —
// versioned, no PHP protocol parity.
package server

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jojomak13/godump/render/text"
	"github.com/jojomak13/godump/wire"
)

// Serve accepts connections on ln until ctx is done, rendering each frame
// to w. Malformed frames are skipped with a notice; the server never
// crashes on hostile input.
func Serve(ctx context.Context, ln net.Listener, w io.Writer) error {
	var wg sync.WaitGroup
	defer wg.Wait()

	go func() {
		<-ctx.Done()
		ln.Close()
	}()

	for {
		conn, err := ln.Accept()
		if err != nil {
			select {
			case <-ctx.Done():
				return nil
			default:
				return err
			}
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			handleConn(conn, w)
		}()
	}
}

func handleConn(conn net.Conn, w io.Writer) {
	defer conn.Close()

	dec := json.NewDecoder(bufio.NewReader(conn))
	for {
		var f wire.Frame
		if err := dec.Decode(&f); err != nil {
			if err != io.EOF {
				fmt.Fprintf(w, "godump: bad frame: %v\n", err)
			}
			return
		}
		renderFrame(w, f)
	}
}

func renderFrame(w io.Writer, f wire.Frame) {
	if f.V != wire.Version {
		fmt.Fprintf(w, "godump: skipping frame version %d (server speaks %d)\n", f.V, wire.Version)
		return
	}

	renderer := text.New(text.Options{Color: true})
	fmt.Fprintf(w, "\x1b[1;38;5;39m%s\x1b[0m\n", f.Source.String())
	if len(f.Context) > 0 {
		fmt.Fprintf(w, "\x1b[38;5;245m%s\x1b[0m\n", contextSummary(f.Context))
	}
	renderer.RenderMany(w, f.Data)
	fmt.Fprintln(w)
}

func contextSummary(m map[string]string) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var sb strings.Builder
	for i, k := range keys {
		if i > 0 {
			sb.WriteByte(' ')
		}
		sb.WriteString(k)
		sb.WriteByte('=')
		sb.WriteString(m[k])
	}
	return sb.String()
}

// Client sends frames to a dump server. A dead, slow, or refusing server is
// a silent miss — never an error.
type Client struct {
	// Addr is the server address.
	Addr string
	// Timeout bounds one dial+write.
	Timeout time.Duration
}

// NewClient builds a fail-open client for addr.
func NewClient(addr string) *Client {
	return &Client{Addr: addr, Timeout: 250 * time.Millisecond}
}

// Send writes one frame and closes the connection.
func (c *Client) Send(f wire.Frame) error {
	conn, err := net.DialTimeout("tcp", c.Addr, c.Timeout)
	if err != nil {
		return err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(c.Timeout))
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = conn.Write(b)
	return err
}
