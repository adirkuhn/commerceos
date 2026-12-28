package documents

import (
	"context"
	"errors"
	"fmt"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/invoices"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// refundFinder reads one refund.
type refundFinder interface {
	FindByID(ctx context.Context, refundID string) (*omsDomain.SalesOrderRefund, error)
}

// RefundCreditNote is the refund message's credit note (#342): once the
// refund's credit note is issued, its number for the template and its PDF
// for the email. A refund with none, or with a draft one, has nothing --
// the customer is never sent a second message once it is issued.
type RefundCreditNote struct {
	db      *gorm.DB
	refunds refundFinder
	docs    *Service
}

func NewRefundCreditNote(db *gorm.DB, refunds refundFinder, docs *Service) RefundCreditNote {
	return RefundCreditNote{db: db, refunds: refunds, docs: docs}
}

// Documents reads the payload's refund_id.
func (r RefundCreditNote) Documents(ctx context.Context, payload map[string]any) (mcDomain.MessageDocuments, error) {
	refundID, _ := payload["refund_id"].(string)
	if refundID == "" {
		return mcDomain.MessageDocuments{}, nil
	}
	var noteID string
	err := tenant.WithTenant(ctx, r.db, func(ctx context.Context) error {
		refund, err := r.refunds.FindByID(ctx, refundID)
		if errors.Is(err, omsDomain.ErrSalesOrderRefundNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if refund.CreditNoteID != nil {
			noteID = *refund.CreditNoteID
		}
		return nil
	})
	if err != nil || noteID == "" {
		return mcDomain.MessageDocuments{}, wrapCreditNote(err)
	}
	note, err := r.docs.d.Invoices.Get(ctx, noteID)
	if err != nil {
		return mcDomain.MessageDocuments{}, wrapCreditNote(err)
	}
	if note.Status != invoices.Issued || note.Number == "" || note.External {
		return mcDomain.MessageDocuments{}, nil
	}
	pdf, err := r.docs.InvoicePDF(ctx, noteID)
	if err != nil {
		return mcDomain.MessageDocuments{}, wrapCreditNote(err)
	}
	return mcDomain.MessageDocuments{
		Data:        map[string]any{"credit_note_number": note.Number},
		Attachments: []messaging.Attachment{{Filename: pdf.Name, ContentType: "application/pdf", Data: pdf.Data}},
	}, nil
}

func wrapCreditNote(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("refundCreditNote: %w", err)
}
