package main

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	schedulerDomain "github.com/adirkuhn/commerceos/domain/scheduler"
)

type countingImports struct{ runs atomic.Int32 }

func (c *countingImports) RunDue(context.Context) error {
	c.runs.Add(1)
	return nil
}

func TestRunMoneybirdImports_RunsOnItsOwnTickerUntilStopped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	imports := &countingImports{}
	done := make(chan struct{})
	go func() {
		runMoneybirdImports(ctx, imports, 5*time.Millisecond)
		close(done)
	}()
	assert.Eventually(t, func() bool { return imports.runs.Load() >= 2 }, time.Second, time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("did not stop")
	}
}

func TestMoneybirdImportIsNoScheduledJob(t *testing.T) {
	assert.NotContains(t, schedulerDomain.JobKeys(), "moneybird_import", "a run takes minutes; it has a lane of its own")
}

// slowImports is a run that needs a moment after the stop to hand its
// import back.
type slowImports struct {
	handedBack atomic.Bool
	took       time.Duration
}

func (s *slowImports) RunDue(ctx context.Context) error {
	<-ctx.Done()
	time.Sleep(s.took)
	s.handedBack.Store(true)
	return nil
}

func TestStartMoneybirdImports_ShutdownWaitsForTheRunToHandBack(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	imports := &slowImports{took: 20 * time.Millisecond}
	wait := startMoneybirdImports(ctx, imports, time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	cancel()
	assert.True(t, wait(time.Second), "finished within the grace")
	assert.True(t, imports.handedBack.Load())
}

func TestStartMoneybirdImports_ShutdownGivesUpAfterTheGrace(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	wait := startMoneybirdImports(ctx, &slowImports{took: time.Second}, time.Millisecond)
	time.Sleep(5 * time.Millisecond)
	cancel()
	assert.False(t, wait(10*time.Millisecond))
}
