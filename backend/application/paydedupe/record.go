// Package paydedupe keeps a payment on a sales invoice or an incoming
// document from being recorded twice by two sources (an import, an order
// rule, a bank match, typed in), and lets the shop list and remove the
// payments recorded twice before this was so (domain/paydedupe).
package paydedupe

import (
	"context"

	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
)

// Recorded says whether the payment a source is about to record on a
// document (stored: the document's payments, their refs not read yet;
// src: the source, its connection and the id it gave the payment) is
// stored already: one that source delivered before (its id kept), else
// the same payment from another source (paydedupe.Existing), which then
// keeps the source's id. linked says the source's id was added now. It
// runs in the caller's tenant transaction.
func Recorded(ctx context.Context, refs paydedupe.Refs, kind paydedupe.Kind, stored []paydedupe.Payment, src dedupe.Ref,
	c paydedupe.Candidate) (id string, found, linked bool, err error) {
	entity := kind.Entity()
	if src.ExternalID != "" {
		got, err := refs.Lookup(ctx, entity, src.Source, src.ConnectionID, []string{src.ExternalID})
		if err != nil {
			return "", false, false, err
		}
		if id, ok := got[src.ExternalID]; ok {
			return id, true, false, nil
		}
	}
	if len(stored) == 0 {
		return "", false, false, nil
	}
	ids := make([]string, len(stored))
	for i, p := range stored {
		ids[i] = p.ID
	}
	of, err := refs.RefsOf(ctx, entity, ids)
	if err != nil {
		return "", false, false, err
	}
	for i := range stored {
		stored[i].Refs = of[stored[i].ID]
	}
	id, ok := paydedupe.Existing(stored, src, c)
	if !ok {
		return "", false, false, nil
	}
	if src.ExternalID != "" {
		ref := src
		ref.Entity, ref.EntityID = entity, id
		if err := refs.Add(ctx, []dedupe.Ref{ref}); err != nil {
			return "", false, false, err
		}
	}
	return id, true, true, nil
}

// Keep keeps the id src gave the payment id just recorded.
func Keep(ctx context.Context, refs paydedupe.Refs, kind paydedupe.Kind, id string, src dedupe.Ref) error {
	if src.ExternalID == "" {
		return nil
	}
	src.Entity, src.EntityID = kind.Entity(), id
	return refs.Add(ctx, []dedupe.Ref{src})
}
