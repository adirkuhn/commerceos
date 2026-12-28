package oms

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/locale"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"gorm.io/gorm"
)

// CustomerMessageRender is the message the shop's template makes of an
// event, as the Message Center would send it. State says whether it would
// go: ready, no_rule, rule_disabled, template_disabled or no_recipient.
type CustomerMessageRender struct {
	State        string
	TemplateName string
	Channel      string
	Recipient    string
	Subject      string
	Body         string
	// Language is the language the message is written in; Wanted the one
	// it is for (they differ when the template has no words in Wanted:
	// then it goes in the shop's).
	Language, Wanted locale.Locale
}

// customerMessagePreviewer renders, without sending, the message an event
// would send -- the Message Center's preview.
type customerMessagePreviewer interface {
	Preview(ctx context.Context, subject string, payload map[string]any) (*CustomerMessageRender, error)
}

// PackingCustomerMessagePreview is the review screen's "Message the
// customer" block: which message fits (ChangeKind, none without refunds
// or replacements), whether it is on by default for the order, and the
// real message (nil without one).
type PackingCustomerMessagePreview struct {
	ChangeKind omsDomain.ItemsChangeKind
	DefaultOn  bool
	Message    *CustomerMessageRender
	// Money is what the refunds come to once the items added with a
	// price are taken off (#335), as finishing records it.
	Money    omsDomain.Settlement
	Currency string
}

// PreviewPackingCustomerMessageUseCase previews, before finishing, the
// message packing would send the customer about what it refunds and
// replaces -- every change of the session as staged now, with staff's
// note. Nothing is saved or sent.
type PreviewPackingCustomerMessageUseCase struct {
	db          *gorm.DB
	sessionRepo omsDomain.PackingSessionRepository
	orders      omsDomain.SalesOrderRepository
	lineItems   omsDomain.SalesOrderLineItemRepository
	scans       omsDomain.PackScanRepository
	message     CustomerMessageDeps
	previewer   customerMessagePreviewer
}

func NewPreviewPackingCustomerMessageUseCase(db *gorm.DB, sessionRepo omsDomain.PackingSessionRepository, orders omsDomain.SalesOrderRepository,
	lineItems omsDomain.SalesOrderLineItemRepository, scans omsDomain.PackScanRepository, message CustomerMessageDeps, previewer customerMessagePreviewer) *PreviewPackingCustomerMessageUseCase {
	return &PreviewPackingCustomerMessageUseCase{db: db, sessionRepo: sessionRepo, orders: orders, lineItems: lineItems, scans: scans, message: message, previewer: previewer}
}

// language is the one staff chose on the review screen ("" none: the
// customer's, the order's, the shop's).
func (uc *PreviewPackingCustomerMessageUseCase) Execute(ctx context.Context, sessionID, note string, language locale.Locale) (*PackingCustomerMessagePreview, error) {
	note, err := validCustomerNote(note)
	if err != nil {
		return nil, fmt.Errorf("previewPackingCustomerMessage: %w", err)
	}
	if err := validMessageLanguage(language); err != nil {
		return nil, fmt.Errorf("previewPackingCustomerMessage: %w", err)
	}
	out := &PackingCustomerMessagePreview{}
	var payload map[string]any
	err = tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		session, err := uc.sessionRepo.FindByID(ctx, sessionID)
		if err != nil {
			return err
		}
		order, err := uc.orders.FindByID(ctx, session.SalesOrderID)
		if err != nil {
			return err
		}
		lines, err := uc.lineItems.ListBySalesOrder(ctx, order.ID)
		if err != nil {
			return err
		}
		scans, err := uc.scans.ListBySession(ctx, sessionID)
		if err != nil {
			return err
		}
		summary, err := summarizeForCustomer(ctx, uc.message.Names, uc.message.Prices, packScanChanges(scans), lines, nil)
		if err != nil {
			return err
		}
		out.ChangeKind, out.DefaultOn, out.Money, out.Currency = summary.Kind(), true, summary.Money, order.CurrencyCode
		if uc.message.Origins != nil {
			origin, err := uc.message.Origins.Of(ctx, order.ID)
			if err != nil {
				return err
			}
			out.DefaultOn = NotifyCustomerByDefault(origin.Origin)
		}
		if summary.Kind() == omsDomain.ItemsChangeNone {
			return nil
		}
		payload = map[string]any{"entity_id": order.ID, "data": map[string]any(itemsChangedData(order, sessionID, sessionID, false, summary, note, messageLanguage{language: language}))}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("previewPackingCustomerMessage: %w", err)
	}
	if payload == nil {
		return out, nil
	}
	if out.Message, err = uc.previewer.Preview(ctx, events.SalesOrderItemsChanged.Subject, payload); err != nil {
		return nil, fmt.Errorf("previewPackingCustomerMessage: %w", err)
	}
	return out, nil
}
