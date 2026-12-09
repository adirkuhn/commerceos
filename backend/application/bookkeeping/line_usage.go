package bookkeeping

import (
	"context"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// mostUsedCount is how many of the most used codes and categories a line
// picker offers first.
const mostUsedCount = 3

// LineUsage is what a shop's recent quote, order and invoice lines were
// taxed at and booked to, most used first. A category "" is the sales
// account (a line without its own category).
type LineUsage struct {
	VATCodeIDs  []string
	CategoryIDs []string
}

// LineUsageReader counts the lines of documents made since a moment.
type LineUsageReader interface {
	MostUsed(ctx context.Context, since time.Time, limit int) (LineUsage, error)
}

// LineUsageUseCase is the shop's most used VAT codes and categories of the
// last year, offered first when picking a line's.
type LineUsageUseCase struct {
	db     *gorm.DB
	reader LineUsageReader
	now    func() time.Time
}

func NewLineUsageUseCase(db *gorm.DB, reader LineUsageReader) *LineUsageUseCase {
	return &LineUsageUseCase{db: db, reader: reader, now: time.Now}
}

// WithClock sets the clock (tests).
func (uc *LineUsageUseCase) WithClock(now func() time.Time) *LineUsageUseCase {
	uc.now = now
	return uc
}

func (uc *LineUsageUseCase) Execute(ctx context.Context) (LineUsage, error) {
	var out LineUsage
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.reader.MostUsed(ctx, uc.now().AddDate(-1, 0, 0), mostUsedCount)
		return err
	})
	if err != nil {
		return LineUsage{}, fmt.Errorf("lineUsage: %w", err)
	}
	return out, nil
}

// CreateVATCodeUseCase adds a sales VAT code of the shop's own.
type CreateVATCodeUseCase struct {
	db     *gorm.DB
	repo   vat.Repository
	outbox eventrecord.Enqueuer
}

func NewCreateVATCodeUseCase(db *gorm.DB, repo vat.Repository, outbox eventrecord.Enqueuer) *CreateVATCodeUseCase {
	return &CreateVATCodeUseCase{db: db, repo: repo, outbox: outbox}
}

func (uc *CreateVATCodeUseCase) Execute(ctx context.Context, name string, rateBasisPoints int) (vat.Code, error) {
	var out vat.Code
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		existing, err := uc.repo.List(ctx)
		if err != nil {
			return err
		}
		code, err := vat.NewSalesCode(tenant.IDFromContext(ctx), name, rateBasisPoints, existing)
		if err != nil {
			return err
		}
		created := []vat.Code{code}
		if err := uc.repo.CreateAll(ctx, created); err != nil {
			return err
		}
		out = created[0]
		return eventrecord.Record(ctx, uc.outbox, events.VATCodeCreated, out.ID,
			eventrecord.Data{"rate_basis_points": out.RateBasisPoints})
	})
	if err != nil {
		return vat.Code{}, fmt.Errorf("createVATCode: %w", err)
	}
	return out, nil
}
