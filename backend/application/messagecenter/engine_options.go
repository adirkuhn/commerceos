package messagecenter

import (
	"context"
	"time"

	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
)

// The engine's optional parts (EvaluateAutomationRulesUseCase), each
// switched on by its With… method.

// WithClock writes messages at now's time instead of the wall clock.
func (uc *EvaluateAutomationRulesUseCase) WithClock(now func() time.Time) *EvaluateAutomationRulesUseCase {
	uc.now = now
	return uc
}

// WithEmailHistory makes the engine record its emails in the tenant's
// sent-email history.
func (uc *EvaluateAutomationRulesUseCase) WithEmailHistory(history sentHistory) *EvaluateAutomationRulesUseCase {
	uc.history = history
	return uc
}

// WithReadReceipts makes the engine ask for read receipts on emails to
// the customer, as the shop's settings say.
func (uc *EvaluateAutomationRulesUseCase) WithReadReceipts(stamper *ReadReceiptStamper) *EvaluateAutomationRulesUseCase {
	uc.receipts = stamper
	return uc
}

type emailLookReader interface {
	Get(ctx context.Context) (mcDomain.EmailLook, error)
}

// WithEmailLook gives the built-in emails the shop's own colour and logo
// (#387).
func (uc *EvaluateAutomationRulesUseCase) WithEmailLook(l emailLookReader) *EvaluateAutomationRulesUseCase {
	uc.look = l
	return uc
}

type trackingSettingsReader interface {
	Get(ctx context.Context) (mcDomain.TrackingSettings, error)
}

// WithTrackingSettings has the shop's TrackingSettings decide whether an
// order's sales channel tells the customer about the parcel itself
// (channel_tells_customer, #343).
func (uc *EvaluateAutomationRulesUseCase) WithTrackingSettings(s trackingSettingsReader) *EvaluateAutomationRulesUseCase {
	uc.tracking = s
	return uc
}

// messageSuppressor reports whether an event's messages need not go
// because the customer was told already -- in the engine's transaction.
type messageSuppressor interface {
	Suppressed(ctx context.Context, payload map[string]any) (bool, error)
}

// WithSuppressor keeps subject's messages from going when s says the
// customer was told already: each matching rule is recorded as skipped
// (mcDomain.SkipToldAlready).
func (uc *EvaluateAutomationRulesUseCase) WithSuppressor(subject string, s messageSuppressor) *EvaluateAutomationRulesUseCase {
	if uc.suppressors == nil {
		uc.suppressors = map[string]messageSuppressor{}
	}
	uc.suppressors[subject] = s
	return uc
}
