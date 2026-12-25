package mbimport

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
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
	// Sales are the invoices the check of imported totals reads and
	// corrects (#301); nil leaves the check off.
	Sales  Sales
	Outbox eventrecord.Enqueuer
	Now    func() time.Time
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
	// ProblemCount is every problem (notes left out), Problems the first
	// of them, notes first.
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
	if tenant.IsTenantOwner(ctx) {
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

// Setup is what the owner sees before an import: whether a token is
// saved, and whether Moneybird's ledger accounts become the chart (none is
// set up) or are linked to the shop's.
type Setup struct {
	TokenSaved bool
	TokenSetAt *time.Time
	// ChartFromMoneybird is true when the shop has no chart of accounts
	// yet: the import sets one up from Moneybird's ledger accounts.
	ChartFromMoneybird bool
}

// Setup reads what an import would start from.
func (s *Service) Setup(ctx context.Context) (*Setup, error) {
	var out Setup
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		saved, err := s.d.Store.StoredToken(ctx)
		if err != nil {
			return err
		}
		if saved != nil {
			at := saved.SetAt
			out.TokenSaved, out.TokenSetAt = true, &at
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("getMoneybirdImportSetup: %w", err)
	}
	_, set, err := s.d.Targets.Chart(ctx)
	if err != nil {
		return nil, fmt.Errorf("getMoneybirdImportSetup: %w", err)
	}
	out.ChartFromMoneybird = !set
	return &out, nil
}

// SaveToken keeps the token, encrypted, once Moneybird accepts it.
func (s *Service) SaveToken(ctx context.Context, apiToken string) (*Setup, error) {
	if err := ownerOnly(ctx); err != nil {
		return nil, err
	}
	t, err := token(apiToken)
	if err != nil {
		return nil, err
	}
	if _, err := s.d.Source.Open(t).Administrations(ctx); err != nil {
		return nil, fmt.Errorf("saveMoneybirdToken: %w", err)
	}
	if err := s.remember(ctx, t); err != nil {
		return nil, fmt.Errorf("saveMoneybirdToken: %w", err)
	}
	return s.Setup(ctx)
}

// RemoveToken forgets the saved token. An import under way keeps its own
// copy until it ends.
func (s *Service) RemoveToken(ctx context.Context) (*Setup, error) {
	if err := ownerOnly(ctx); err != nil {
		return nil, err
	}
	err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		saved, err := s.d.Store.StoredToken(ctx)
		if err != nil || saved == nil {
			return err
		}
		if err := s.d.Store.DeleteToken(ctx); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.MoneybirdImportTokenRemoved, tenant.IDFromContext(ctx), eventrecord.Data{})
	})
	if err != nil {
		return nil, fmt.Errorf("removeMoneybirdToken: %w", err)
	}
	return s.Setup(ctx)
}

// tokenFor is the token given, else the saved one.
func (s *Service) tokenFor(ctx context.Context, given string) (t string, wasGiven bool, err error) {
	if t = strings.TrimSpace(given); t != "" {
		return t, true, nil
	}
	var saved *mbimport.SavedToken
	if err := tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		saved, err = s.d.Store.StoredToken(ctx)
		return err
	}); err != nil {
		return "", false, err
	}
	if saved == nil {
		return "", false, mbimport.ErrTokenRequired
	}
	if t, err = s.d.Sealer.Open(saved.Sealed); err != nil || t == "" {
		return "", false, mbimport.ErrTokenRequired
	}
	return t, false, nil
}

// remember saves a token Moneybird accepted, unless it is the one saved.
func (s *Service) remember(ctx context.Context, t string) error {
	return tenant.WithTenant(ctx, s.d.DB, func(ctx context.Context) error {
		saved, err := s.d.Store.StoredToken(ctx)
		if err != nil {
			return err
		}
		if saved != nil {
			if same, err := s.d.Sealer.Open(saved.Sealed); err == nil && same == t {
				return nil
			}
		}
		sealed, err := s.d.Sealer.Seal(t)
		if err != nil {
			return err
		}
		if err := s.d.Store.SaveToken(ctx, mbimport.SavedToken{Sealed: sealed, SetAt: s.d.Now().UTC()}); err != nil {
			return err
		}
		return eventrecord.Record(ctx, s.d.Outbox, events.MoneybirdImportTokenSaved, tenant.IDFromContext(ctx), eventrecord.Data{})
	})
}

// Administrations lists what the token (or the saved one) can read, for
// the owner to pick; a token given and accepted is saved.
func (s *Service) Administrations(ctx context.Context, apiToken string) ([]mbimport.Administration, error) {
	if err := ownerOnly(ctx); err != nil {
		return nil, err
	}
	t, given, err := s.tokenFor(ctx, apiToken)
	if err != nil {
		return nil, err
	}
	list, err := s.d.Source.Open(t).Administrations(ctx)
	if err != nil {
		return nil, fmt.Errorf("listMoneybirdAdministrations: %w", err)
	}
	if given {
		if err := s.remember(ctx, t); err != nil {
			return nil, fmt.Errorf("listMoneybirdAdministrations: %w", err)
		}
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

// Start queues an import of the administration with the token given (or
// the saved one), one import at a time. A shop with no chart of accounts
// gets one from Moneybird's ledger accounts.
func (s *Service) Start(ctx context.Context, apiToken, administrationID string) (*mbimport.Job, error) {
	if err := ownerOnly(ctx); err != nil {
		return nil, err
	}
	t, given, err := s.tokenFor(ctx, apiToken)
	if err != nil {
		return nil, err
	}
	admin, err := s.administration(ctx, t, administrationID)
	if err != nil {
		return nil, fmt.Errorf("startMoneybirdImport: %w", err)
	}
	if given {
		if err := s.remember(ctx, t); err != nil {
			return nil, fmt.Errorf("startMoneybirdImport: %w", err)
		}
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
// again (or the saved one); records already taken in are skipped.
func (s *Service) Resume(ctx context.Context, apiToken string) (*mbimport.Job, error) {
	if err := ownerOnly(ctx); err != nil {
		return nil, err
	}
	t, given, err := s.tokenFor(ctx, apiToken)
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
	if given {
		if err := s.remember(ctx, t); err != nil {
			return nil, fmt.Errorf("resumeMoneybirdImport: %w", err)
		}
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
	in := func(ctx context.Context, f func(ctx context.Context) error) error {
		return tenant.WithTenant(ctx, s.d.DB, f)
	}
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
