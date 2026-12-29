package wire

import (
	"encoding/json"
	"net"
	"time"
)

// sendFrame is the dialing half of the wire: bounded, fail-open by
// contract (its error is the caller's signal to give up silently).
func sendFrame(addr string, f Frame) error {
	conn, err := net.DialTimeout("tcp", addr, Timeout)
	if err != nil {
		return err
	}
	defer conn.Close()

	_ = conn.SetDeadline(time.Now().Add(Timeout))
	b, err := json.Marshal(f)
	if err != nil {
		return err
	}
	b = append(b, '\n')
	_, err = conn.Write(b)
	return err
}
