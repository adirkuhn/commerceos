package scheduler

import (
	"context"
	"errors"
	"log"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type documentSender interface {
	DueDocumentSends(ctx context.Context, kind appdocuments.SendKind) ([]docsend.Due, error)
	SendPlannedDocument(ctx context.Context, kind appdocuments.SendKind, id, sendID string) error
}

// RunDocumentScheduledSendsUseCase emails, for every shop, the quotes and
// order confirmations planned to go out by now. One that fails (no email
// connection, the mail server) is logged and tried again on the next run;
// once sent it is recorded, so none goes twice.
type RunDocumentScheduledSendsUseCase struct {
	docs  documentSender
	kinds []appdocuments.SendKind
}

func NewRunDocumentScheduledSendsUseCase(docs documentSender, kinds ...appdocuments.SendKind) *RunDocumentScheduledSendsUseCase {
	return &RunDocumentScheduledSendsUseCase{docs: docs, kinds: kinds}
}

func (uc *RunDocumentScheduledSendsUseCase) Run(ctx context.Context) error {
	var errs []error
	for _, kind := range uc.kinds {
		list, err := uc.docs.DueDocumentSends(ctx, kind)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, d := range list {
			if err := uc.docs.SendPlannedDocument(tenant.AsTenant(ctx, d.TenantID), kind, d.DocumentID, d.SendID); err != nil {
				log.Printf("planned %s email %s: %v", kind, d.SendID, err)
			}
		}
	}
	return errors.Join(errs...)
}
