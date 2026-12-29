// Package wire holds the dump-server wire format and its fail-open sender.
// A small leaf both the root package and the server import, keeping their
// dependency one-way.
package wire

import (
	"time"

	"github.com/jojomak13/godump/cloner"
)

// Version is the wire-protocol version of dump frames.
const Version = 1

// Timeout bounds one client dial+write.
const Timeout = 250 * time.Millisecond

// Source locates a dump call.
type Source struct {
	// File is the path of the calling file.
	File string `json:"file"`
	// Line is the calling line.
	Line int `json:"line"`
	// Fn is the calling function's name.
	Fn string `json:"fn"`
}

// String renders the source as "fn\n    at file:line".
func (s Source) String() string {
	switch {
	case s.Fn != "" && s.File != "":
		return s.Fn + "\n    at " + s.File + ":" + itoa(s.Line)
	case s.File != "":
		return s.File + ":" + itoa(s.Line)
	case s.Fn != "":
		return s.Fn
	}
	return "unknown"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// Frame is one dump's wire payload: newline-delimited JSON on the socket.
type Frame struct {
	// V is the wire-protocol version.
	V int `json:"v"`
	// Source locates the dump call.
	Source Source `json:"source"`
	// Context carries request metadata (request ID, method, path) — never
	// the dumped payload.
	Context map[string]string `json:"context,omitempty"`
	// Time is when the dump happened.
	Time time.Time `json:"time"`
	// Data is the tree of cloned nodes.
	Data []cloner.Node `json:"data"`
}

// SendFrame writes one frame to the dump server at addr and closes the
// connection. A dead, slow, or refusing server is the returned error —
// callers treat it as a silent miss.
func SendFrame(addr string, f Frame) error {
	return sendFrame(addr, f)
}
