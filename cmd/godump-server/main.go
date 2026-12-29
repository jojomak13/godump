// Command godump-server runs the godump dump server standalone, without a
// Laravel application — for plain Go programs using godump.Dump with an
// explicit server configuration.
//
// Usage:
//
//	go run github.com/jojomak13/godump/cmd/godump-server [addr]
package main

import (
	"context"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"syscall"

	"github.com/jojomak13/godump/server"
)

func main() {
	addr := flag.String("addr", "127.0.0.1:9912", "listen address")
	flag.Parse()

	ln, err := net.Listen("tcp", *addr)
	if err != nil {
		fmt.Fprintf(os.Stderr, "godump-server: %v\n", err)
		os.Exit(1)
	}
	defer ln.Close()

	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()

	fmt.Printf("godump server listening on %s — waiting for dumps\n", ln.Addr())

	if err := server.Serve(ctx, ln, os.Stdout); err != nil {
		fmt.Fprintf(os.Stderr, "godump-server: %v\n", err)
		os.Exit(1)
	}
}
