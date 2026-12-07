package mbimport

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// runBudget is how long one scheduler run works on an import before it
// saves and gives the scheduler back; the next run goes on.
const runBudget = 4 * time.Minute

// Deps are the service's collaborators.
type Deps struct {
	DB      *gorm.DB
	Store   mbimport.Store
	Source  Source
	Sealer  Sealer
	Targets Targets
	Outbox  eventrecord.Enqueuer
	Now     func() time.Time
}

// Service runs the import use cases.
type Service struct{ d Deps }

func NewService(d Deps) *Service {
	if d.Now == nil {
		d.Now = time.Now
	}
	return &Service{d: d}
}

// Status is the shop's latest import with its problems so far.
type Status struct {
	Job      *mbimport.Job
	Problems []mbimport.Problem
	// ProblemCount is every problem, Problems the first of them.
	ProblemCount int
	// Summary counts what the administration's contacts became.
	Summary mbimport.Summary
	// Reviews are the first contacts waiting for the owner's decision,
	// ReviewCount all of them.
	Reviews     []mbimport.Review
	ReviewCount int
	// Candidates are the records here the reviews were held against, by
	// kind and id.
	Candidates map[string]mbimport.Known
}

// CandidateKey is how Status.Candidates is keyed.
func CandidateKey(kind, id string) string { return kind + "/" + id }

const listedProblems = 200

func ownerOnly(ctx context.Context) error {
	switch tenant.RoleFromContext(ctx) {
	case tenant.RoleCustomerOwner, tenant.RoleSuperAdmin:
		return nil
	}
	return mbimport.ErrOwnerOnly
}

func token(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", mbimport.ErrTokenRequired
	}
	return s, nil
}

// Administrations lists what the token can read, for the owner to pick.
func (s *Service) Administrations(ctx context.Context, apiToken string) ([]mbimport.Administration, error) {
	if err := ownerOnly(ctx); err != nil {
		return nil, err
	}
	t, err := token(apiToken)
	if err != nil {
		return nil, err
	}
	list, err := s.d.Source.Open(t).Administrations(ctx)
	if err != nil {
		return nil, fmt.Errorf("listMoneybirdAdministrations: %w", err)
	}
	return list, nil
}

func (s *Service) administration(ctx context.Context, t, id string) (mbimport.Administration, error) {
	list, err := s.d.Source.Open(t).Administrations(ctx)
	if err != nil {
		return mbimport.Administration{}, err
	}
	for _, a := range list {
		if a.ID == strings.TrimSpace(id) {
			return a, nil
		}
	}
	return mbimport.Administration{}, mbimport.ErrUnknownAdministration
}

// Start queues an import of the administration. The shop needs its chart
// of accounts, and one import at a time.
func (s *Service) Start(ctx context.Context, apiToken, administrationID string) (*mbimport.Job, error) {
	if err := ownerOnly(ctx); err != nil {
		return nil, err
	}
	t, err := token(apiToken)
	if err != nil {
		return nil, err
	}
	if _, set, err := s.d.Targets.Chart(ctx); err != nil {
		return nil, fmt.Errorf("startMoneybirdImport: %w", err)
	} else if !set {
		return nil, mbimport.ErrNeedsChart
	}
	admin, err := s.administration(ctx, t, administrationID)
	if err != nil {
		return nil, fmt.Errorf("startMoneybirdImport: %w", err)
	}
	sealed, err := s.d.Sealer.Seal(t)
	if err != nil {
		return nil, fmt.Errorf("startMoneybirdImport: %w", err)
	}
	var out *mbimport.Job
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		latest, err := s.d.Store.Latest(ctx)
		if err != nil && !errors.Is(err, mbimport.ErrNotFound) {
			return err
		}
		if latest != nil && latest.State.Active() {
			return mbimport.ErrRunning
		}
		out = mbimport.NewJob(tenant.IDFromContext(ctx), admin, sealed, s.d.Now().UTC())
		if err := s.d.Store.Create(ctx, out); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.MoneybirdImportStarted, out.ID, eventrecord.Data{"steps": len(out.Progress)})
	})
	if err != nil {
		return nil, fmt.Errorf("startMoneybirdImport: %w", err)
	}
	return out, nil
}

// Status is the shop's latest import; ErrNotFound before the first.
func (s *Service) Status(ctx context.Context) (*Status, error) {
	var out Status
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		j, err := s.d.Store.Latest(ctx)
		if err != nil {
			return err
		}
		out.Job = j
		if out.Problems, out.ProblemCount, err = s.d.Store.Problems(ctx, j.ID, listedProblems); err != nil {
			return err
		}
		if out.Summary, err = s.d.Store.Summary(ctx, j.AdministrationID); err != nil {
			return err
		}
		out.Reviews, out.ReviewCount, err = s.d.Store.PendingReviews(ctx, j.AdministrationID, listedProblems)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("getMoneybirdImport: %w", err)
	}
	if out.Candidates, err = s.candidates(ctx, out.Reviews); err != nil {
		return nil, fmt.Errorf("getMoneybirdImport: %w", err)
	}
	return &out, nil
}

// Cancel stops the import under way and forgets its token.
func (s *Service) Cancel(ctx context.Context) (*mbimport.Job, error) {
	if err := ownerOnly(ctx); err != nil {
		return nil, err
	}
	var out *mbimport.Job
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		j, err := s.d.Store.Latest(ctx)
		if err != nil {
			return err
		}
		if err := j.Cancel(s.d.Now().UTC()); err != nil {
			return err
		}
		if err := s.d.Store.Save(ctx, j); err != nil {
			return err
		}
		out = j
		return eventrecord.Record(ctx, s.d.Outbox, events.MoneybirdImportCancelled, j.ID, progressData(j))
	})
	if err != nil {
		return nil, fmt.Errorf("cancelMoneybirdImport: %w", err)
	}
	return out, nil
}

// Resume goes on with a stopped or failed import, with the token given
// again; records already taken in are skipped.
func (s *Service) Resume(ctx context.Context, apiToken string) (*mbimport.Job, error) {
	if err := ownerOnly(ctx); err != nil {
		return nil, err
	}
	t, err := token(apiToken)
	if err != nil {
		return nil, err
	}
	var out *mbimport.Job
	err = tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		j, err := s.d.Store.Latest(ctx)
		if err != nil {
			return err
		}
		if j.State != mbimport.Failed && j.State != mbimport.Cancelled {
			return mbimport.ErrNotResumable
		}
		if _, err := s.administration(ctx, t, j.AdministrationID); err != nil {
			return err
		}
		sealed, err := s.d.Sealer.Seal(t)
		if err != nil {
			return err
		}
		if err := j.Resume(sealed, s.d.Now().UTC()); err != nil {
			return err
		}
		if err := s.d.Store.Save(ctx, j); err != nil {
			return err
		}
		out = j
		return eventrecord.Record(ctx, s.d.Outbox, events.MoneybirdImportResumed, j.ID, progressData(j))
	})
	if err != nil {
		return nil, fmt.Errorf("resumeMoneybirdImport: %w", err)
	}
	return out, nil
}

// candidates reads the records the reviews were held against.
func (s *Service) candidates(ctx context.Context, reviews []mbimport.Review) (map[string]mbimport.Known, error) {
	out := map[string]mbimport.Known{}
	read := map[string]func(context.Context) ([]mbimport.Known, error){
		mbimport.PartyCustomer: s.d.Targets.Customers, mbimport.PartySupplier: s.d.Targets.Suppliers}
	for kind, list := range read {
		need := false
		for _, rv := range reviews {
			need = need || rv.Kind == kind
		}
		if !need {
			continue
		}
		known, err := list(ctx)
		if err != nil {
			return nil, err
		}
		for _, k := range known {
			out[CandidateKey(kind, k.ID)] = k
		}
	}
	return out, nil
}

// Decide carries out the owner's choice for a contact held for review:
// merged into the record it was held against, or added new. Documents
// that wait for it come in when the import runs again.
func (s *Service) Decide(ctx context.Context, kind string, source mbimport.ID, d mbimport.Decision) (*mbimport.Review, error) {
	if err := ownerOnly(ctx); err != nil {
		return nil, err
	}
	if !mbimport.ValidPartyKind(kind) {
		return nil, mbimport.ErrNotFound
	}
	in := func(ctx context.Context, f func(ctx context.Context) error) error { return tenant.WithTenant(ctx, s.d.DB, f) }
	var admin string
	var rv *mbimport.Review
	err := in(ctx, func(ctx context.Context) error {
		j, err := s.d.Store.Latest(ctx)
		if err != nil {
			return err
		}
		admin = j.AdministrationID
		if rv, err = s.d.Store.Review(ctx, admin, kind, source); err != nil {
			return err
		}
		return rv.Decide(d, s.d.Now().UTC())
	})
	if err != nil {
		return nil, fmt.Errorf("decideMoneybirdContact: %w", err)
	}
	if _, err := carryOut(ctx, s.d.Targets, s.d.Store, in, admin, *rv); err != nil {
		return nil, fmt.Errorf("decideMoneybirdContact: %w", err)
	}
	err = in(ctx, func(ctx context.Context) error {
		if err := s.d.Store.SaveReview(ctx, admin, *rv); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.MoneybirdImportContactDecided, string(rv.SourceID),
			eventrecord.Data{"kind": rv.Kind, "decision": string(rv.Decision)})
	})
	if err != nil {
		return nil, fmt.Errorf("decideMoneybirdContact: %w", err)
	}
	return rv, nil
}

// progressData is what an event says of an import: counts only, never a
// name, number or amount from the administration.
func progressData(j *mbimport.Job) eventrecord.Data {
	done, failed := 0, 0
	for _, p := range j.Progress {
		done += p.Done
		failed += p.Failed
	}
	return eventrecord.Data{"state": string(j.State), "step": j.Step, "records": done, "problems": failed}
}

// Run is the scheduler's job (moneybird_import): RunDue.
func (s *Service) Run(ctx context.Context) error { return s.RunDue(ctx) }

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

func (s *Service) run(ctx context.Context, j *mbimport.Job) error {
	tok, err := s.d.Sealer.Open(j.SealedToken)
	if err != nil {
		j.Stop("the token could not be read", s.d.Now().UTC())
		return s.save(ctx, j, true)
	}
	start := s.d.Now()
	r := &run{s: s, job: j, reader: s.d.Source.Open(tok), deadline: start.Add(runBudget)}
	j.Start(start.UTC())
	if err := s.save(ctx, j, false); err != nil {
		return ignoreCancel(err)
	}
	for j.State == mbimport.Running {
		err := r.step(ctx)
		now := s.d.Now().UTC()
		switch {
		case errors.Is(err, errCancelled):
			return nil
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
