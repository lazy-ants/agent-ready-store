// Command agentready audits whether an online store is ready for AI shopping
// agents.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/lazy-ants/agent-ready-store/internal/cli"
)

// version is set at build time: -ldflags "-X main.version=v1.2.3".
var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Run(ctx, os.Args[1:], os.Stdout, os.Stderr, cli.Env{Version: version})
	stop()
	os.Exit(code)
}
