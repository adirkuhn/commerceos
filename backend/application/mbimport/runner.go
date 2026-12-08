package mbimport

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

//events:none -- the only write of its own is claiming a due import for
// this scheduler (Store.Claim), bookkeeping of the run; the import raises
// started, resumed, finished and failed itself, and what it takes in is
// raised by the shop's own use cases (Targets).

// RunDue works on every shop's due import, one after the other (the
// scheduler runs it as super admin).
func (s *Service) RunDue(ctx context.Context) error {
	var due []mbimport.Job
	err := tenant.WithTenant(tenant.WithSuperAdmin(ctx), s.d.DB, func(ctx context.Context) error {
		var err error
		due, err = s.d.Store.Due(ctx, s.d.Now().UTC())
		return err
	})
	if err != nil {
		return fmt.Errorf("runMoneybirdImports: %w", err)
	}
	for i := range due {
		shop := tenant.AsTenant(ctx, due[i].TenantID)
		if err := s.run(shop, &due[i]); err != nil {
			log.Printf("moneybird import %s: %v", due[i].ID, err)
		}
	}
	return nil
}

func (s *Service) run(ctx context.Context, j *mbimport.Job) error {
	tok, err := s.d.Sealer.Open(j.SealedToken)
	if err != nil {
		j.Stop("the token could not be read", s.d.Now().UTC())
		return s.save(ctx, j, true)
	}
	start := s.d.Now()
	claimed := false
	if err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		var err error
		claimed, err = s.d.Store.Claim(ctx, j.ID, start.UTC())
		return err
	}); err != nil || !claimed {
		return err
	}
	r := &run{s: s, job: j, reader: s.d.Source.Open(tok), deadline: start.Add(runBudget)}
	j.Start(start.UTC())
	for j.State == mbimport.Running {
		err := r.step(ctx)
		now := s.d.Now().UTC()
		switch {
		case errors.Is(err, errCancelled):
			return nil
		case ctx.Err() != nil:
			// The scheduler is stopping: hand the import back as due now,
			// saved past the stop, so the next scheduler goes on at once
			// instead of waiting StaleAfter.
			j.Pause(now)
			saveCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), handBackTimeout)
			defer cancel()
			return ignoreCancel(s.save(saveCtx, j, false))
		case errors.Is(err, errOutOfTime):
			j.Pause(now)
			return ignoreCancel(s.save(ctx, j, false))
		case errors.Is(err, mbimport.ErrTokenRejected):
			j.Stop(describe(err), now)
		case err != nil:
			log.Printf("moneybird import %s, step %s: %v", j.ID, j.Current().Kind, err)
			j.Fail(describe(err), now)
		default:
			j.Next(now)
		}
		if err := s.save(ctx, j, !j.State.Active()); err != nil {
			return ignoreCancel(err)
		}
	}
	return nil
}

// Run is RunDue, for the scheduler's import lane.
func (s *Service) Run(ctx context.Context) error { return s.RunDue(ctx) }

// save writes the job in its own transaction, unless the owner cancelled
// it meanwhile: then errCancelled stops the run.
var errCancelled = errors.New("the import was cancelled")

func (s *Service) save(ctx context.Context, j *mbimport.Job, finished bool) error {
	return tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		now, err := s.d.Store.Latest(ctx)
		if err != nil {
			return err
		}
		if now.ID == j.ID && now.State == mbimport.Cancelled {
			return errCancelled
		}
		if err := s.d.Store.Save(ctx, j); err != nil {
			return err
		}
		if !finished {
			return nil
		}
		subject := events.MoneybirdImportFinished
		if j.State == mbimport.Failed {
			subject = events.MoneybirdImportFailed
		}
		return eventrecord.Record(ctx, s.d.Outbox, subject, j.ID, progressData(j))
	})
}

// handBackTimeout bounds the save of an import handed back on a stop.
const handBackTimeout = 5 * time.Second

func ignoreCancel(err error) error {
	if errors.Is(err, errCancelled) {
		return nil
	}
	return err
}

// describe is what the owner reads of a run that failed: the error code's
// message when it has one, else a general line. It never carries a token.
func describe(err error) string {
	var coded *errs.Coded
	if errors.As(err, &coded) {
		return coded.Error()
	}
	return "Moneybird could not be read; the import tries again later"
}
