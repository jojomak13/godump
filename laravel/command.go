package laravel

import (
	"context"
	"fmt"
	"net"
	"os"

	godump "github.com/jojomak13/godump"
	"github.com/jojomak13/godump/server"
	"go.laravel.com/console"
)

// ServeCommand is the `godump:serve` console command: it listens for dump
// frames and renders them in the terminal.
type ServeCommand struct {
	// Config carries the resolved godump configuration.
	Config *godump.Config
}

// Name implements laravel.Command.
func (ServeCommand) Name() string { return "godump:serve" }

// Description implements laravel.Command.
func (ServeCommand) Description() string {
	return "Listen for godump frames and render them in the terminal"
}

// Signals traps interrupts so Ctrl+C cancels the listener cleanly.
func (ServeCommand) Signals() []os.Signal {
	return console.ShutdownSignals()
}

// Run implements laravel.Command. Its context is canceled on SIGINT/SIGTERM;
// because the command traps signals, it also reads c.Signals and stops on
// the first one.
func (c ServeCommand) Run(ctx context.Context, con *console.Console) error {
	addr := c.Config.Server
	if addr == "" {
		addr = "127.0.0.1:9912"
	}

	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("godump:serve: %w", err)
	}
	defer ln.Close()

	con.Step(fmt.Sprintf("godump server listening on %s — waiting for dumps", ln.Addr()))

	// Trapped signals arrive on con.Signals rather than ending the
	// context; watch both so a simulated (or real) Ctrl+C stops us.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	if con.Signals != nil {
		go func() {
			select {
			case <-con.Signals:
				cancel()
			case <-ctx.Done():
			}
		}()
	}

	err = server.Serve(ctx, ln, con.Stdout())
	// A signal-stopped server returns nil: the command stopped on
	// purpose, like the framework's own signal-trapping commands.
	if ctx.Err() != nil {
		return nil
	}
	return err
}

// compile-time interface check.
var _ interface {
	Name() string
	Description() string
	Run(context.Context, *console.Console) error
} = ServeCommand{}
