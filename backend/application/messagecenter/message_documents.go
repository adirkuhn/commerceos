package messagecenter

import (
	"context"
	"maps"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

// documentSource gives an event's message its documents (#342: a refund's
// issued credit note); it reads in transactions of its own, so it is
// asked before the engine's.
type documentSource interface {
	Documents(ctx context.Context, payload map[string]any) (mcDomain.MessageDocuments, error)
}

// WithDocuments sends subject's messages with what s gives: its values in
// the template data, its files with every email.
func (uc *EvaluateAutomationRulesUseCase) WithDocuments(subject string, s documentSource) *EvaluateAutomationRulesUseCase {
	if uc.documents == nil {
		uc.documents = map[string]documentSource{}
	}
	uc.documents[subject] = s
	return uc
}

// documentsFor are subject's documents for payload, and payload with
// their values added; none when subject has no source.
func (uc *EvaluateAutomationRulesUseCase) documentsFor(ctx context.Context, subject string, payload map[string]any) (mcDomain.MessageDocuments, map[string]any, error) {
	s, ok := uc.documents[subject]
	if !ok {
		return mcDomain.MessageDocuments{}, payload, nil
	}
	docs, err := s.Documents(ctx, payload)
	if err != nil || len(docs.Data) == 0 {
		return docs, payload, err
	}
	with := maps.Clone(payload)
	maps.Copy(with, docs.Data)
	return docs, with, nil
}
