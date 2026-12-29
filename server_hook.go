package godump

import (
	"time"

	"github.com/jojomak13/godump/wire"
)

// serverForward bridges the root package to the wire sender: root → wire
// only, server → wire only; no cycle. The send is fail-open: a dead or
// lazy server is a reported miss, never an error to the caller's request.
func serverForward(addr string, e Entry) error {
	f := wire.Frame{
		V:      Version,
		Source: e.Source,
		Time:   time.Now(),
		Data:   e.Nodes,
	}
	return wire.SendFrame(addr, f)
}
