package repositories

import (
	"context"
	"fmt"
	"time"

	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
)

// The provider payouts part of BankingRepo (banking.PayoutRepository):
// payouts a payment provider's payout report brought into its account,
// with the movements each settles. Totals are summed from the lines.

var _ banking.PayoutRepository = (*BankingRepo)(nil)

type providerPayoutModel struct {
	ID                string  `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID          string  `gorm:"type:uuid"`
	AccountID         string  `gorm:"type:uuid"`
	ImportID          *string `gorm:"type:uuid"`
	ExternalID        string
	PaidOn            time.Time `gorm:"type:date"`
	BankTransactionID *string   `gorm:"type:uuid"`
	FeeTransactionID  *string   `gorm:"type:uuid"`
	CreatedAt         time.Time
}

func (providerPayoutModel) TableName() string { return "provider_payouts" }

type providerPayoutLineModel struct {
	ID               string `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID         string `gorm:"type:uuid"`
	PayoutID         string `gorm:"type:uuid"`
	ExternalID       string
	Kind             string
	OccurredOn       time.Time `gorm:"type:date"`
	GrossMinor       int64
	FeeMinor         int64
	PaymentRef       string
	ChargeRef        string
	Description      string
	InvoicePaymentID *string `gorm:"type:uuid"`
	TransactionID    *string `gorm:"type:uuid"`
}

func (providerPayoutLineModel) TableName() string { return "provider_payout_lines" }

// payoutTotalsSQL sums a payout's lines (l) as banking.PayoutTotals does.
const payoutTotalsSQL = `COUNT(l.id) AS lines,
	COALESCE(SUM(l.gross_minor - l.fee_minor), 0) AS net_minor,
	COALESCE(SUM(l.fee_minor - CASE WHEN l.kind = 'fee' THEN l.gross_minor ELSE 0 END), 0) AS fees_minor,
	COALESCE(SUM(l.gross_minor) FILTER (WHERE l.kind = 'charge'), 0) AS charges_minor,
	COALESCE(SUM(l.gross_minor) FILTER (WHERE l.kind = 'refund'), 0) AS refunds_minor,
	COALESCE(SUM(l.gross_minor) FILTER (WHERE l.kind = 'dispute'), 0) AS disputes_minor,
	COALESCE(SUM(l.gross_minor) FILTER (WHERE l.kind = 'other'), 0) AS other_minor`

type payoutSummaryRow struct {
	Payout        providerPayoutModel `gorm:"embedded"`
	Lines         int
	NetMinor      int64
	FeesMinor     int64
	ChargesMinor  int64
	RefundsMinor  int64
	DisputesMinor int64
	OtherMinor    int64
}

func (r *BankingRepo) KnownPayouts(ctx context.Context, accountID string, externalIDs []string) (map[string]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for start := 0; start < len(externalIDs); start += keyChunk {
		chunk := externalIDs[start:min(start+keyChunk, len(externalIDs))]
		var rows []providerPayoutModel
		if err := tx.Select("id, external_id").Where("account_id = ? AND external_id IN ?", accountID, chunk).Find(&rows).Error; err != nil {
			return nil, fmt.Errorf("bankingRepo.KnownPayouts: %w", err)
		}
		for _, m := range rows {
			out[m.ExternalID] = m.ID
		}
	}
	return out, nil
}

func (r *BankingRepo) AddPayouts(ctx context.Context, ps []banking.ProviderPayout) error {
	if len(ps) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	rows := make([]providerPayoutModel, len(ps))
	for i, p := range ps {
		rows[i] = providerPayoutModel{TenantID: p.TenantID, AccountID: p.AccountID, ImportID: p.ImportID, ExternalID: p.ExternalID,
			PaidOn: p.PaidOn, BankTransactionID: p.BankTransactionID, FeeTransactionID: p.FeeTransactionID, CreatedAt: p.CreatedAt}
	}
	if err := tx.CreateInBatches(&rows, 500).Error; err != nil {
		return fmt.Errorf("bankingRepo.AddPayouts: %w", err)
	}
	var lines []providerPayoutLineModel
	for i := range ps {
		ps[i].ID = rows[i].ID
		for _, l := range ps[i].Lines {
			lines = append(lines, providerPayoutLineModel{TenantID: ps[i].TenantID, PayoutID: rows[i].ID, ExternalID: l.ExternalID,
				Kind: string(l.Kind), OccurredOn: l.OccurredOn, GrossMinor: l.GrossMinor, FeeMinor: l.FeeMinor, PaymentRef: l.PaymentRef,
				ChargeRef: l.ChargeRef, Description: l.Description, InvoicePaymentID: l.InvoicePaymentID, TransactionID: l.TransactionID})
		}
	}
	if len(lines) == 0 {
		return nil
	}
	if err := tx.CreateInBatches(&lines, 500).Error; err != nil {
		return fmt.Errorf("bankingRepo.AddPayouts lines: %w", err)
	}
	n := 0
	for i := range ps {
		for j := range ps[i].Lines {
			ps[i].Lines[j].ID, ps[i].Lines[j].PayoutID = lines[n].ID, ps[i].ID
			n++
		}
	}
	return nil
}

func (r *BankingRepo) ListPayouts(ctx context.Context, accountID string, page, perPage int) ([]banking.PayoutSummary, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err := tx.Model(&providerPayoutModel{}).Where("account_id = ?", accountID).Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("bankingRepo.ListPayouts count: %w", err)
	}
	// The page's payouts first (provider_payouts_account_idx), then their
	// lines summed once.
	var rows []payoutSummaryRow
	if err := tx.Raw(`SELECT p.*, `+payoutTotalsSQL+`
		FROM (SELECT * FROM provider_payouts WHERE account_id = ? ORDER BY paid_on DESC, id LIMIT ? OFFSET ?) p
		LEFT JOIN provider_payout_lines l ON l.payout_id = p.id
		GROUP BY p.id, p.tenant_id, p.account_id, p.import_id, p.external_id, p.paid_on, p.bank_transaction_id, p.fee_transaction_id, p.created_at
		ORDER BY p.paid_on DESC, p.id`, accountID, perPage, (page-1)*perPage).Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("bankingRepo.ListPayouts: %w", err)
	}
	out := make([]banking.PayoutSummary, len(rows))
	for i, row := range rows {
		out[i] = banking.PayoutSummary{ProviderPayout: payoutFromModel(row.Payout), Totals: banking.PayoutTotals{
			ChargesMinor: row.ChargesMinor, RefundsMinor: row.RefundsMinor, DisputesMinor: row.DisputesMinor, OtherMinor: row.OtherMinor,
			FeesMinor: row.FeesMinor, NetMinor: row.NetMinor, Lines: row.Lines}}
	}
	return out, int(total), nil
}

func (r *BankingRepo) GetPayout(ctx context.Context, id string) (*banking.ProviderPayout, error) {
	ps, err := r.PayoutsByIDs(ctx, []string{id})
	if err != nil {
		return nil, err
	}
	if len(ps) == 0 {
		return nil, banking.ErrProviderPayoutNotFound
	}
	return &ps[0], nil
}

// payoutLineRow is a line with the invoice its linked payment pays.
type payoutLineRow struct {
	Line          providerPayoutLineModel `gorm:"embedded"`
	InvoiceID     string
	InvoiceNumber string
}

func (r *BankingRepo) PayoutsByIDs(ctx context.Context, ids []string) ([]banking.ProviderPayout, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ms []providerPayoutModel
	if err := tx.Where("id IN ?", ids).Find(&ms).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.PayoutsByIDs: %w", err)
	}
	var lines []payoutLineRow
	if err := tx.Raw(`SELECT l.*, COALESCE(i.id::text, '') AS invoice_id, COALESCE(i.number, '') AS invoice_number
		FROM provider_payout_lines l
		LEFT JOIN invoice_payments p ON p.id = l.invoice_payment_id
		LEFT JOIN invoices i ON i.id = p.invoice_id
		WHERE l.payout_id IN ?
		ORDER BY l.occurred_on, l.external_id`, ids).Scan(&lines).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.PayoutsByIDs lines: %w", err)
	}
	by := map[string]*banking.ProviderPayout{}
	for _, m := range ms {
		p := payoutFromModel(m)
		by[m.ID] = &p
	}
	for _, row := range lines {
		l := row.Line
		p := by[l.PayoutID]
		if p == nil {
			continue
		}
		p.Lines = append(p.Lines, banking.PayoutLine{ID: l.ID, PayoutID: l.PayoutID, ExternalID: l.ExternalID, Kind: bankfile.PayoutKind(l.Kind),
			OccurredOn: l.OccurredOn, GrossMinor: l.GrossMinor, FeeMinor: l.FeeMinor, PaymentRef: l.PaymentRef, ChargeRef: l.ChargeRef,
			Description: l.Description, InvoicePaymentID: l.InvoicePaymentID, TransactionID: l.TransactionID,
			InvoiceID: row.InvoiceID, InvoiceNumber: row.InvoiceNumber})
	}
	out := make([]banking.ProviderPayout, 0, len(ids))
	for _, id := range ids {
		if p := by[id]; p != nil {
			out = append(out, *p)
		}
	}
	return out, nil
}

func (r *BankingRepo) ImportPayouts(ctx context.Context, importID string) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var ids []string
	if err := tx.Model(&providerPayoutModel{}).Where("import_id = ?", importID).Order("id").Pluck("id", &ids).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.ImportPayouts: %w", err)
	}
	return ids, nil
}

func payoutFromModel(m providerPayoutModel) banking.ProviderPayout {
	return banking.ProviderPayout{ID: m.ID, TenantID: m.TenantID, AccountID: m.AccountID, ImportID: m.ImportID, ExternalID: m.ExternalID,
		PaidOn: m.PaidOn, BankTransactionID: m.BankTransactionID, FeeTransactionID: m.FeeTransactionID, CreatedAt: m.CreatedAt}
}
