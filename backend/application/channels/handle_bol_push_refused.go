package channels

import (
	"context"
	"fmt"

	"github.com/adirkuhn/commerceos/domain/events"
)

// BolPushRefused is one channels.bol_offer.push_refused event.
type BolPushRefused struct {
	Offer  BolRefusedOffer
	Notice BolPushRefusedNotice
}

// Steps of HandleBolPushRefusedUseCase, kept in processed_events next to
// the event id so a redelivery does not repeat a step that is done.
const (
	bolPushRefusedStockStep  = "bol-push-refused:stock-zero"
	bolPushRefusedNoticeStep = "bol-push-refused:notice"
)

type refusedOfferStockZeroer interface {
	Execute(ctx context.Context, in BolRefusedOffer) (bool, error)
}

type bolPushRefusedNotifier interface {
	Execute(ctx context.Context, n BolPushRefusedNotice) error
}

// HandleBolPushRefusedUseCase acts on a refused Bol push (GitHub issue
// 178): it sets the old offer's stock to 0, then tells the shop. When
// setting the stock fails, the shop is told the old offer is still on
// sale, and the error is returned so the event is delivered again (with
// the consumers' usual backoff, then the dead-letter queue) -- the notice
// is sent once, not on every retry. A refusal resolved before it is
// handled sets nothing and tells nothing.
type HandleBolPushRefusedUseCase struct {
	steps    events.ProcessedEventRepository
	stock    refusedOfferStockZeroer
	notifier bolPushRefusedNotifier
}

func NewHandleBolPushRefusedUseCase(steps events.ProcessedEventRepository, stock refusedOfferStockZeroer, notifier bolPushRefusedNotifier) *HandleBolPushRefusedUseCase {
	return &HandleBolPushRefusedUseCase{steps: steps, stock: stock, notifier: notifier}
}

func (uc *HandleBolPushRefusedUseCase) Execute(ctx context.Context, eventID string, r BolPushRefused) error {
	noticeSent, err := uc.steps.IsProcessed(ctx, eventID, bolPushRefusedNoticeStep)
	if err != nil {
		return fmt.Errorf("handleBolPushRefused: %w", err)
	}
	stockDone, err := uc.steps.IsProcessed(ctx, eventID, bolPushRefusedStockStep)
	if err != nil {
		return fmt.Errorf("handleBolPushRefused: %w", err)
	}

	var stockErr error
	if !stockDone {
		zeroed, err := uc.stock.Execute(ctx, r.Offer)
		switch {
		case err != nil:
			stockErr = err
		case !zeroed:
			// Resolved already: no notice either. The notice step is
			// marked first, so a redelivery never takes "stock done" for
			// "set to 0".
			if err := uc.steps.MarkProcessed(ctx, eventID, bolPushRefusedNoticeStep); err != nil {
				return fmt.Errorf("handleBolPushRefused: %w", err)
			}
			noticeSent = true
			fallthrough
		default:
			if err := uc.steps.MarkProcessed(ctx, eventID, bolPushRefusedStockStep); err != nil {
				return fmt.Errorf("handleBolPushRefused: %w", err)
			}
		}
	}

	if !noticeSent {
		n := r.Notice
		n.StockNotZeroed = stockErr != nil
		if err := uc.notifier.Execute(ctx, n); err != nil {
			return fmt.Errorf("handleBolPushRefused: %w", err)
		}
		if err := uc.steps.MarkProcessed(ctx, eventID, bolPushRefusedNoticeStep); err != nil {
			return fmt.Errorf("handleBolPushRefused: %w", err)
		}
	}
	if stockErr != nil {
		return fmt.Errorf("handleBolPushRefused: %w", stockErr)
	}
	return nil
}
