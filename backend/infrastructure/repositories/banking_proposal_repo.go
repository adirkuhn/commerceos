package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/banking"
)

type bankMatchProposalModel struct {
	ID                 string    `gorm:"primaryKey;type:uuid;default:gen_random_uuid()"`
	TenantID           string    `gorm:"type:uuid"`
	TransactionID      string    `gorm:"type:uuid"`
	InvoiceID          *string   `gorm:"type:uuid"`
	IncomingDocumentID *string   `gorm:"type:uuid"`
	Reasons            textArray `gorm:"type:text[]"`
	RejectedAt         *time.Time
	CreatedAt          time.Time
}

func (bankMatchProposalModel) TableName() string { return "bank_match_proposals" }

func proposalToModel(p banking.Proposal) bankMatchProposalModel {
	m := bankMatchProposalModel{TenantID: p.TenantID, TransactionID: p.TransactionID, Reasons: textArray{}, RejectedAt: p.RejectedAt, CreatedAt: p.CreatedAt}
	if m.CreatedAt.IsZero() {
		m.CreatedAt = time.Now().UTC()
	}
	target := p.TargetID
	if p.Kind == banking.TargetInvoice {
		m.InvoiceID = &target
	} else {
		m.IncomingDocumentID = &target
	}
	for _, r := range p.Reasons {
		m.Reasons = append(m.Reasons, string(r))
	}
	return m
}

func proposalFromModel(m bankMatchProposalModel) banking.Proposal {
	p := banking.Proposal{ID: m.ID, TenantID: m.TenantID, TransactionID: m.TransactionID, RejectedAt: m.RejectedAt, CreatedAt: m.CreatedAt}
	if m.InvoiceID != nil {
		p.Kind, p.TargetID = banking.TargetInvoice, *m.InvoiceID
	} else if m.IncomingDocumentID != nil {
		p.Kind, p.TargetID = banking.TargetIncoming, *m.IncomingDocumentID
	}
	for _, r := range m.Reasons {
		p.Reasons = append(p.Reasons, banking.Reason(r))
	}
	return p
}

func (r *BankingRepo) UnmatchedTransactions(ctx context.Context) ([]banking.Transaction, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []bankTransactionModel
	if err := tx.Model(&bankTransactionModel{}).Select(transactionColumns).Where(linkedSQL + " = 0").
		Order("booking_date, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.UnmatchedTransactions: %w", err)
	}
	out := make([]banking.Transaction, len(rows))
	for i, m := range rows {
		out[i] = transactionFromModel(m)
	}
	return out, nil
}

func (r *BankingRepo) Proposals(ctx context.Context) ([]banking.Proposal, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var rows []bankMatchProposalModel
	if err := tx.Select("id, tenant_id, transaction_id, invoice_id, incoming_document_id, rejected_at, created_at").
		Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("bankingRepo.Proposals: %w", err)
	}
	out := make([]banking.Proposal, len(rows))
	for i, m := range rows {
		out[i] = proposalFromModel(m)
	}
	return out, nil
}

func (r *BankingRepo) AddProposals(ctx context.Context, ps []banking.Proposal) error {
	if len(ps) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	rows := make([]bankMatchProposalModel, len(ps))
	for i, p := range ps {
		rows[i] = proposalToModel(p)
	}
	if err := tx.CreateInBatches(&rows, 500).Error; err != nil {
		return fmt.Errorf("bankingRepo.AddProposals: %w", err)
	}
	for i := range ps {
		ps[i].ID = rows[i].ID
	}
	return nil
}

func (r *BankingRepo) DeleteProposals(ctx context.Context, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	if err := tx.Where("id IN ?", ids).Delete(&bankMatchProposalModel{}).Error; err != nil {
		return fmt.Errorf("bankingRepo.DeleteProposals: %w", err)
	}
	return nil
}

func (r *BankingRepo) DropOpenProposals(ctx context.Context, transactionID string, kind banking.Target, targetID string) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	q := tx.Where("rejected_at IS NULL")
	switch {
	case targetID != "" && kind == banking.TargetInvoice:
		q = q.Where("transaction_id = ? OR invoice_id = ?", transactionID, targetID)
	case targetID != "" && kind == banking.TargetIncoming:
		q = q.Where("transaction_id = ? OR incoming_document_id = ?", transactionID, targetID)
	default:
		q = q.Where("transaction_id = ?", transactionID)
	}
	if err := q.Delete(&bankMatchProposalModel{}).Error; err != nil {
		return fmt.Errorf("bankingRepo.DropOpenProposals: %w", err)
	}
	return nil
}

func (r *BankingRepo) GetProposal(ctx context.Context, id string) (*banking.Proposal, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var m bankMatchProposalModel
	if err := tx.Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, banking.ErrProposalNotFound
		}
		return nil, fmt.Errorf("bankingRepo.GetProposal: %w", err)
	}
	p := proposalFromModel(m)
	return &p, nil
}

func (r *BankingRepo) RejectProposal(ctx context.Context, id string, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Model(&bankMatchProposalModel{}).Where("id = ? AND rejected_at IS NULL", id).Update("rejected_at", at)
	if res.Error != nil {
		return fmt.Errorf("bankingRepo.RejectProposal: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return banking.ErrProposalNotFound
	}
	return nil
}

// proposalViewRow names its proposal field: GORM skips an embedded field
// of an unexported type.
type proposalViewRow struct {
	Proposal  bankMatchProposalModel `gorm:"embedded"`
	Label     string
	PartyName string
}

// openProposalsFrom picks the open proposals of transactions still
// unmatched; bank_transactions is not aliased, as linkedSQL names it.
const openProposalsFrom = `FROM bank_match_proposals p
	JOIN bank_transactions ON bank_transactions.id = p.transaction_id
	WHERE p.rejected_at IS NULL AND ` + linkedSQL + ` = 0`

func (r *BankingRepo) ListOpenProposals(ctx context.Context, f banking.ProposalFilter) ([]banking.ProposalView, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	where, args := "", []any{}
	if f.AccountID != "" {
		where, args = " AND bank_transactions.account_id = ?", append(args, f.AccountID)
	}
	var total int64
	if err := tx.Raw("SELECT COUNT(*) "+openProposalsFrom+where, args...).Scan(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("bankingRepo.ListOpenProposals count: %w", err)
	}
	per := f.PerPage
	if per <= 0 || per > bankListMax {
		per = 50
	}
	page := f.Page
	if page < 1 {
		page = 1
	}
	var rows []proposalViewRow
	if err := tx.Raw(`SELECT p.id, p.tenant_id, p.transaction_id, p.invoice_id, p.incoming_document_id, p.reasons, p.rejected_at, p.created_at,
			COALESCE(i.number, d.reference, '') AS label, COALESCE(i.bill_to_name, s.name, '') AS party_name
		FROM (SELECT p.*, bank_transactions.booking_date AS sort_date `+openProposalsFrom+where+`
			ORDER BY bank_transactions.booking_date DESC, p.transaction_id LIMIT ? OFFSET ?) p
		LEFT JOIN invoices i ON i.id = p.invoice_id
		LEFT JOIN incoming_documents d ON d.id = p.incoming_document_id
		LEFT JOIN suppliers s ON s.id = d.supplier_id
		ORDER BY p.sort_date DESC, p.transaction_id`, append(args, per, (page-1)*per)...).Scan(&rows).Error; err != nil {
		return nil, 0, fmt.Errorf("bankingRepo.ListOpenProposals: %w", err)
	}
	ids := make([]string, len(rows))
	for i, row := range rows {
		ids[i] = row.Proposal.TransactionID
	}
	ts, err := r.TransactionsByIDs(ctx, ids)
	if err != nil {
		return nil, 0, err
	}
	byID := make(map[string]banking.Transaction, len(ts))
	for _, t := range ts {
		byID[t.ID] = t
	}
	out := make([]banking.ProposalView, len(rows))
	for i, row := range rows {
		out[i] = banking.ProposalView{Proposal: proposalFromModel(row.Proposal), Transaction: byID[row.Proposal.TransactionID],
			Label: row.Label, PartyName: row.PartyName}
	}
	return out, int(total), nil
}
