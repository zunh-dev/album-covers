// Command covers prints album and cover art links for a Spotify or TIDAL artist,
// or the full-size cover link of one TIDAL album.
package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/zunh-dev/album-covers/internal/cli"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Execute(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}
