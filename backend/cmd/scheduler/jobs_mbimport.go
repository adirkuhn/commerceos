package main

import (
	"context"
	"log"
	"time"
)

// moneybirdImportPollInterval is how soon a queued import from Moneybird
// starts, and goes on after a run that used up its time.
const moneybirdImportPollInterval = 15 * time.Second

// moneybirdImportShutdownGrace is how long a stopping scheduler waits for
// a run to hand its import back: under Docker's 10s stop timeout.
const moneybirdImportShutdownGrace = 8 * time.Second

type dueMoneybirdImports interface {
	RunDue(ctx context.Context) error
}

// runMoneybirdImports works on the shops' imports from Moneybird in a lane
// of its own: a run takes minutes (Moneybird's rate limit), and the
// scheduled jobs, sends and expiries among them, must not wait behind it.
func runMoneybirdImports(ctx context.Context, imports dueMoneybirdImports, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := imports.RunDue(ctx); err != nil {
				log.Printf("moneybird import: %v", err)
			}
		}
	}
}

// startMoneybirdImports runs the import loop in the background. The
// returned wait blocks, up to grace, until the loop has stopped after ctx
// ends -- so a run being stopped can hand its import back before the
// process exits. It reports whether the loop stopped in time.
func startMoneybirdImports(ctx context.Context, imports dueMoneybirdImports, interval time.Duration) func(grace time.Duration) bool {
	done := make(chan struct{})
	go func() {
		defer close(done)
		runMoneybirdImports(ctx, imports, interval)
	}()
	return func(grace time.Duration) bool {
		select {
		case <-done:
			return true
		case <-time.After(grace):
			return false
		}
	}
}
