//go:build integration

package repositories

import (
	"context"

	"github.com/adirkuhn/commerceos/domain/vatreturn"
)

// CorrectionRowsQuery is CorrectionRows' rows query and arguments, for a
// plan test.
func (r *VATReturnRepo) CorrectionRowsQuery(ctx context.Context, p vatreturn.Period) (string, []any) {
	tx, err := r.tx(ctx)
	if err != nil {
		panic(err)
	}
	args, err := vatArgs(ctx, p.Start, p.End)
	if err == nil {
		err = addLock(tx, args)
	}
	if err != nil {
		panic(err)
	}
	return rowsSelect + changesPeriod + rowsGroup, []any{args}
}

// ChangedSinceFiledQuery is ChangedSinceFiled's query and arguments, for
// a plan test.
func (r *VATReturnRepo) ChangedSinceFiledQuery(ctx context.Context, ps []vatreturn.Period) (string, []any) {
	tx, err := r.tx(ctx)
	if err != nil {
		panic(err)
	}
	q, args, err := r.changedQuery(ctx, tx, ps)
	if err != nil {
		panic(err)
	}
	return q, []any{args}
}
