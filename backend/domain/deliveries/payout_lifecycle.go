package deliveries

import (
	"context"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrPayoutFileNotFound = errs.New("DELIVERY_PAYOUT_FILE_NOT_FOUND", "the file is not on this payment")
	ErrPayoutFileType     = errs.New("DELIVERY_PAYOUT_FILE_TYPE", "the proof of payment must be a PDF or a picture (JPEG, PNG, WebP)")
	ErrPayoutFileTooBig   = errs.New("DELIVERY_PAYOUT_FILE_TOO_BIG", "the file is empty or larger than 10 MB")
)

// MaxPayoutFileBytes is the largest proof of payment kept.
const MaxPayoutFileBytes = 10 << 20

var payoutFileTypes = map[string]bool{
	"application/pdf": true,
	"image/jpeg":      true,
	"image/png":       true,
	"image/webp":      true,
}

// MarkPaidInput is how a payment was made. PaidOn is required;
// InvoiceReference is the courier's invoice (empty for a private person
// without one); a nil Note keeps the note.
type MarkPaidInput struct {
	InvoiceReference string
	PaidOn           time.Time
	Note             *string
}

// MarkPaid records that an open payment was made.
func (p *Payout) MarkPaid(in MarkPaidInput, now time.Time) error {
	if p.Status != PayoutOpen {
		return ErrPayoutNotOpen
	}
	if in.PaidOn.IsZero() {
		return ErrPayoutPaidOnRequired
	}
	paidOn := time.Date(in.PaidOn.Year(), in.PaidOn.Month(), in.PaidOn.Day(), 0, 0, 0, 0, time.UTC)
	p.Status = PayoutPaid
	p.InvoiceReference = strings.TrimSpace(in.InvoiceReference)
	p.PaidOn = &paidOn
	p.PaidAt = &now
	if in.Note != nil {
		p.Note = strings.TrimSpace(*in.Note)
	}
	return nil
}

// PayoutFile is a proof of payment kept with a payment (a bank transfer
// receipt, a photo of a signed cash receipt).
type PayoutFile struct {
	ID          string
	PayoutID    string
	TenantID    string
	FileName    string
	ContentType string
	SizeBytes   int64
	URL         string
	UploadedAt  time.Time
}

// CheckPayoutFile tells whether a file can be kept as proof of payment.
func CheckPayoutFile(contentType string, size int64) error {
	if !payoutFileTypes[contentType] {
		return ErrPayoutFileType
	}
	if size <= 0 || size > MaxPayoutFileBytes {
		return ErrPayoutFileTooBig
	}
	return nil
}

// NewPayoutFile is a stored file to keep with the payment; a voided
// payment takes no more files.
func NewPayoutFile(p *Payout, name, contentType string, size int64, url string, now time.Time) (*PayoutFile, error) {
	if p.Status == PayoutVoided {
		return nil, ErrPayoutAlreadyVoided
	}
	if err := CheckPayoutFile(contentType, size); err != nil {
		return nil, err
	}
	name = strings.TrimSpace(name)
	if name == "" {
		name = "proof"
	}
	return &PayoutFile{
		PayoutID: p.ID, TenantID: p.TenantID, FileName: name, ContentType: contentType,
		SizeBytes: size, URL: url, UploadedAt: now,
	}, nil
}

// PayoutFileRepository keeps the files of payments.
type PayoutFileRepository interface {
	AddFile(ctx context.Context, f *PayoutFile) error
	GetFile(ctx context.Context, payoutID, fileID string) (*PayoutFile, error)
	RemoveFile(ctx context.Context, payoutID, fileID string) error
}

// OrderCustomerReader tells each order's customer (none for a guest
// order), so a delivery links to the customer without copying them.
type OrderCustomerReader interface {
	CustomerIDs(ctx context.Context, salesOrderIDs []string) (map[string]string, error)
}
