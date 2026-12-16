// Command gopro9 controls a GoPro HERO9 Black over a USB-C cable.
package main

import (
	"context"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"github.com/kazilotus/gopro9-cli/internal/cli"
)

func init() {
	// "stream view" drives a Cocoa window, which must run on the process's
	// main thread. Pin the main goroutine to it before anything else runs.
	runtime.LockOSThread()
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	code := cli.Main(ctx, os.Args[1:], cli.Stdio{In: os.Stdin, Out: os.Stdout, Err: os.Stderr})
	stop()
	os.Exit(code)
}
