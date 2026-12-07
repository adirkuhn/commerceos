package main

import (
	"context"
	"log"
	"time"
)

// moneybirdImportPollInterval is how soon a queued import from Moneybird
// starts, and goes on after a run that used up its time.
const moneybirdImportPollInterval = 15 * time.Second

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
