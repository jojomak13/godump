package godump

import (
	"time"

	"github.com/jojomak13/godump/wire"
)

// serverForward bridges the root package to the wire sender: root → wire
// only, server → wire only; no cycle.
func serverForward(addr string, e Entry) {
	f := wire.Frame{
		V:      Version,
		Source: e.Source,
		Time:   time.Now(),
		Data:   e.Nodes,
	}
	_ = wire.SendFrame(addr, f) // fail-open: dead server is a miss
}
