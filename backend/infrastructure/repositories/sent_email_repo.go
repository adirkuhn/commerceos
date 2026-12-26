package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/domain/sendstate"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

type sentEmailModel struct {
	ID string `gorm:"column:id"`
}

// SentEmailRepo implements mcDomain.SentEmailRepository.
type SentEmailRepo struct {
	db *gorm.DB
}

func NewSentEmailRepo(db *gorm.DB) *SentEmailRepo { return &SentEmailRepo{db: db} }

var _ mcDomain.SentEmailRepository = (*SentEmailRepo)(nil)

func (r *SentEmailRepo) tx(ctx context.Context) (*gorm.DB, error) {
	tx, ok := txctx.FromContext(ctx)
	if !ok {
		return nil, errors.New("sentEmailRepo: operation called outside a transaction")
	}
	return tx.WithContext(ctx), nil
}

func (r *SentEmailRepo) Create(ctx context.Context, e *mcDomain.SentEmail) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	channel := string(e.Channel)
	if channel == "" {
		channel = string(messaging.ChannelEmail)
	}
	var ids []string
	err = tx.Raw(`INSERT INTO sent_emails (tenant_id, source, channel, recipient, subject, html_body, status, reason, rule_id, template_id,
			trigger_subject, sales_order_id, customer_id, sent_by, message_id, dedupe_key, created_at, language)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (tenant_id, dedupe_key) WHERE dedupe_key IS NOT NULL DO NOTHING
		RETURNING id`,
		e.TenantID, string(e.Source), channel, e.Recipient, e.Subject, e.HTMLBody, string(e.Status), e.Reason, optionalID(e.RuleID),
		optionalID(e.TemplateID), e.TriggerSubject, optionalID(e.SalesOrderID), optionalID(e.CustomerID), e.SentBy, optional(e.MessageID),
		optional(e.DedupeKey), e.CreatedAt, string(e.Language)).Scan(&ids).Error
	if err != nil {
		return fmt.Errorf("sentEmailRepo.Create: %w", err)
	}
	if len(ids) == 0 && e.DedupeKey != "" {
		// Saved before under the key: a failed one goes again, as e.
		err = tx.Raw(`UPDATE sent_emails SET status = ?, reason = ?, recipient = ?, subject = ?, html_body = ?, sent_by = ?, created_at = ?,
				finished_at = NULL, message_id = ?, language = ?
			WHERE tenant_id = ? AND dedupe_key = ? AND status = 'failed'
			RETURNING id`, string(e.Status), e.Reason, e.Recipient, e.Subject, e.HTMLBody, e.SentBy, e.CreatedAt, optional(e.MessageID), string(e.Language),
			e.TenantID, e.DedupeKey).
			Scan(&ids).Error
		if err != nil {
			return fmt.Errorf("sentEmailRepo.Create: %w", err)
		}
	}
	if len(ids) == 0 {
		return mcDomain.ErrSentEmailDuplicate
	}
	e.ID = ids[0]
	return nil
}

func (r *SentEmailRepo) Finish(ctx context.Context, id string, status mcDomain.SentEmailStatus, reason string, at time.Time) error {
	tx, err := r.tx(ctx)
	if err != nil {
		return err
	}
	res := tx.Exec(`UPDATE sent_emails SET status = ?, reason = ?, finished_at = ? WHERE id = ? AND status = 'sending'`,
		string(status), reason, at, id)
	if res.Error != nil {
		return fmt.Errorf("sentEmailRepo.Finish: %w", res.Error)
	}
	if res.RowsAffected == 0 {
		return mcDomain.ErrSentEmailNotSending
	}
	return nil
}

// sentEmailRow is a message of any source as the Sent list reads it.
type sentEmailRow struct {
	ID             string    `gorm:"column:id"`
	TenantID       string    `gorm:"column:tenant_id"`
	Source         string    `gorm:"column:source"`
	Channel        string    `gorm:"column:channel"`
	Recipient      string    `gorm:"column:recipient"`
	Subject        string    `gorm:"column:subject"`
	HTMLBody       string    `gorm:"column:html_body"`
	Status         string    `gorm:"column:status"`
	Reason         string    `gorm:"column:reason"`
	RuleID         *string   `gorm:"column:rule_id"`
	TemplateID     *string   `gorm:"column:template_id"`
	TriggerSubject string    `gorm:"column:trigger_subject"`
	InvoiceID      *string   `gorm:"column:invoice_id"`
	InvoiceNumber  string    `gorm:"column:invoice_number"`
	CreditNote     bool      `gorm:"column:credit_note"`
	QuoteID        *string   `gorm:"column:quote_id"`
	QuoteNumber    string    `gorm:"column:quote_number"`
	SalesOrderID   *string   `gorm:"column:sales_order_id"`
	OrderNumber    string    `gorm:"column:order_number"`
	CustomerID     *string   `gorm:"column:customer_id"`
	CustomerName   string    `gorm:"column:customer_name"`
	SentBy         string    `gorm:"column:sent_by"`
	MessageID      string    `gorm:"column:message_id"`
	Language       string    `gorm:"column:language"`
	CreatedAt      time.Time `gorm:"column:created_at"`
	// Reads is a JSON array of {recipient, at}, first read first.
	Reads string `gorm:"column:reads"`
}

// documentSendState is a document send's state, read from when it was
// planned, claimed and ended (domain/sendstate.Of): a claim that never
// ended is unknown after sendstate.StuckAfter.
var documentSendState = fmt.Sprintf(`CASE WHEN s.sent_at IS NOT NULL THEN 'sent'
            WHEN s.failed_at IS NOT NULL THEN 'failed'
            WHEN s.claimed_at IS NULL THEN 'scheduled'
            WHEN s.claimed_at < now() - interval '%d seconds' THEN 'unknown'
            ELSE 'sending' END`, int(sendstate.StuckAfter.Seconds()))

// sentEmailsSQL is every message of the shop as one list (RLS keeps each
// table to the tenant): the saved messages, and the emails of its
// invoices, quotes and order confirmations, read from each document's
// sends, not copied -- listed when they went or failed, else when they
// started going or are planned for; a cancelled one never went and a
// send marked by hand was no email. A saved message still sending after
// sendstate.StuckAfter is unknown. %[1]s is the saved message's body,
// %[2]s a document email's; the order's number and the customer's name
// are read with them.
var sentEmailsSQL = fmt.Sprintf(`
SELECT e.*, COALESCE(o.number, '') AS order_number,
       COALESCE((SELECT json_agg(json_build_object('recipient', r.recipient, 'at', r.read_at) ORDER BY r.read_at, r.recipient)
                 FROM sent_message_reads r WHERE r.tenant_id = e.tenant_id AND r.sent_id = e.id), '[]')::text AS reads,
       CASE WHEN c.id IS NULL THEN ''
            WHEN c.customer_type = 'company' AND btrim(c.company_name) <> '' THEN btrim(c.company_name)
            ELSE COALESCE(NULLIF(btrim(btrim(c.first_name) || ' ' || btrim(c.last_name)), ''), NULLIF(btrim(c.billing_company), ''), c.email, '')
       END AS customer_name
FROM (
    SELECT id, tenant_id, source, channel, recipient, subject, %%[1]s AS html_body,
           CASE WHEN status = 'sending' AND created_at < now() - interval '%[1]d seconds' THEN 'unknown' ELSE status END AS status,
           reason, rule_id, template_id, trigger_subject, NULL::uuid AS invoice_id, '' AS invoice_number, FALSE AS credit_note,
           NULL::uuid AS quote_id, '' AS quote_number, sales_order_id, customer_id, sent_by, COALESCE(message_id, '') AS message_id, language, created_at
    FROM sent_emails
    WHERE tenant_id = NULLIF(?, '')::uuid
    UNION ALL
    SELECT s.id, s.tenant_id, 'invoice', 'email', COALESCE(array_to_string(s.recipients, ', '), ''), COALESCE(s.subject, ''), %%[2]s,
           %[2]s, COALESCE(s.error, ''), NULL::uuid, NULL::uuid, '',
           s.invoice_id, i.number, i.credits_invoice_id IS NOT NULL, NULL::uuid, '', i.sales_order_id, i.customer_id, s.created_by, '', i.language,
           COALESCE(s.sent_at, s.failed_at, s.claimed_at, s.scheduled_for)
    FROM invoice_sends s JOIN invoices i ON i.tenant_id = s.tenant_id AND i.id = s.invoice_id
    WHERE s.tenant_id = NULLIF(?, '')::uuid AND s.method = 'email' AND s.cancelled_at IS NULL
    UNION ALL
    SELECT s.id, s.tenant_id, 'quote', 'email', COALESCE(array_to_string(s.recipients, ', '), ''), COALESCE(s.subject, ''), %%[2]s,
           %[2]s, s.error, NULL::uuid, NULL::uuid, '',
           NULL::uuid, '', FALSE, s.quote_id, COALESCE('Q-' || lpad(q.number::text, 4, '0'), ''), NULL::uuid, q.customer_id, s.created_by, '', '',
           COALESCE(s.sent_at, s.failed_at, s.claimed_at, s.scheduled_for)
    FROM quote_sends s JOIN quotes q ON q.tenant_id = s.tenant_id AND q.id = s.quote_id
    WHERE s.tenant_id = NULLIF(?, '')::uuid AND s.method = 'email' AND s.cancelled_at IS NULL
    UNION ALL
    SELECT s.id, s.tenant_id, 'order', 'email', COALESCE(array_to_string(s.recipients, ', '), ''), COALESCE(s.subject, ''), %%[2]s,
           %[2]s, s.error, NULL::uuid, NULL::uuid, '',
           NULL::uuid, '', FALSE, NULL::uuid, '', s.sales_order_id, so.customer_id, s.created_by, '', so.language,
           COALESCE(s.sent_at, s.failed_at, s.claimed_at, s.scheduled_for)
    FROM sales_order_sends s JOIN sales_orders so ON so.tenant_id = s.tenant_id AND so.id = s.sales_order_id
    WHERE s.tenant_id = NULLIF(?, '')::uuid AND s.method = 'email' AND s.cancelled_at IS NULL
) e
LEFT JOIN sales_orders o ON o.tenant_id = e.tenant_id AND o.id = e.sales_order_id
LEFT JOIN customers c ON c.tenant_id = e.tenant_id AND c.id = e.customer_id`, int(sendstate.StuckAfter.Seconds()), documentSendState)

// sentEmails is that list (with who read each email: the reads of its
// id, kept for a saved message or a document's send), with or without
// bodies. The tenant is named
// as well as kept by RLS, so each side reads its tenant index -- and a
// super admin, whom RLS lets through, sees the shop of their token only.
// Without a tenant there is no shop: the list is empty (NULL matches no
// row), not an error from an empty id read as a uuid, nor every
// shop's messages.
func sentEmails(ctx context.Context, tx *gorm.DB, bodies bool) *gorm.DB {
	q := fmt.Sprintf(sentEmailsSQL, "''", "''")
	if bodies {
		q = fmt.Sprintf(sentEmailsSQL, "html_body", "COALESCE(s.body, '')")
	}
	id := tenant.IDFromContext(ctx)
	return tx.Table("("+q+") AS m", id, id, id, id)
}

func (r *SentEmailRepo) List(ctx context.Context, f mcDomain.SentEmailFilter) ([]mcDomain.SentEmail, int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, 0, err
	}
	f = f.Normalized()
	q, ok := filtered(sentEmails(ctx, tx, false), f)
	if !ok {
		return nil, 0, nil
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, fmt.Errorf("sentEmailRepo.List: %w", err)
	}
	var rows []sentEmailRow
	err = q.Order("created_at DESC, id DESC").Limit(f.PerPage).Offset((f.Page - 1) * f.PerPage).Find(&rows).Error
	if err != nil {
		return nil, 0, fmt.Errorf("sentEmailRepo.List: %w", err)
	}
	return toSentEmails(rows), int(total), nil
}

// filtered narrows the list by f; ok false when an id filter is no uuid
// (it matches nothing).
func filtered(q *gorm.DB, f mcDomain.SentEmailFilter) (*gorm.DB, bool) {
	if f.Status != "" {
		q = q.Where("status = ?", string(f.Status))
	}
	if f.Source != "" {
		q = q.Where("source = ?", string(f.Source))
	}
	if f.Channel != "" {
		q = q.Where("channel = ?", string(f.Channel))
	}
	for col, id := range map[string]string{"sales_order_id": f.SalesOrderID, "customer_id": f.CustomerID} {
		if id == "" {
			continue
		}
		if _, err := uuid.Parse(id); err != nil {
			return nil, false
		}
		q = q.Where(col+" = ?", id)
	}
	if s := strings.TrimSpace(f.Query); s != "" {
		like := "%" + escapeLike(s) + "%"
		q = q.Where("(recipient ILIKE ? OR subject ILIKE ? OR invoice_number ILIKE ? OR quote_number ILIKE ? OR order_number ILIKE ?)",
			like, like, like, like, like)
	}
	if f.From != nil {
		q = q.Where("created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("created_at < ?", *f.To)
	}
	return q, true
}

func (r *SentEmailRepo) FindByID(ctx context.Context, id string) (*mcDomain.SentEmail, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(id); err != nil {
		return nil, mcDomain.ErrSentEmailNotFound
	}
	var m sentEmailRow
	if err := sentEmails(ctx, tx, true).Where("id = ?", id).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, mcDomain.ErrSentEmailNotFound
		}
		return nil, fmt.Errorf("sentEmailRepo.FindByID: %w", err)
	}
	e := withHTML(m.toDomain())
	return &e, nil
}

func (r *SentEmailRepo) Export(ctx context.Context, customerID string) ([]mcDomain.SentEmail, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := uuid.Parse(customerID); err != nil {
		return nil, nil
	}
	var rows []sentEmailRow
	if err := sentEmails(ctx, tx, true).Where("customer_id = ?", customerID).Order("created_at, id").Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("sentEmailRepo.Export: %w", err)
	}
	out := toSentEmails(rows)
	for i := range out {
		out[i] = withHTML(out[i])
	}
	return out, nil
}

// withHTML is a document email's text as HTML, like a saved message.
func withHTML(e mcDomain.SentEmail) mcDomain.SentEmail {
	if e.Source.Document() {
		e.HTMLBody = messaging.TextHTML(e.HTMLBody)
	}
	return e
}

// readsOf is a row's reads, from their JSON; none when unreadable.
func readsOf(js string) []mcDomain.SentEmailRead {
	var rows []struct {
		Recipient string    `json:"recipient"`
		At        time.Time `json:"at"`
	}
	if js == "" || json.Unmarshal([]byte(js), &rows) != nil || len(rows) == 0 {
		return nil
	}
	out := make([]mcDomain.SentEmailRead, len(rows))
	for i, r := range rows {
		out[i] = mcDomain.SentEmailRead{Recipient: r.Recipient, At: r.At.UTC()}
	}
	return out
}

func toSentEmails(rows []sentEmailRow) []mcDomain.SentEmail {
	out := make([]mcDomain.SentEmail, len(rows))
	for i, m := range rows {
		out[i] = m.toDomain()
	}
	return out
}

func (m sentEmailRow) toDomain() mcDomain.SentEmail {
	return mcDomain.SentEmail{
		ID: m.ID, TenantID: m.TenantID, Source: mcDomain.SentEmailSource(m.Source), Channel: messaging.Channel(m.Channel), Recipient: m.Recipient,
		Subject: m.Subject, HTMLBody: m.HTMLBody, Status: mcDomain.SentEmailStatus(m.Status), Reason: m.Reason,
		RuleID: derefID(m.RuleID), TemplateID: derefID(m.TemplateID), TriggerSubject: m.TriggerSubject,
		InvoiceID: derefID(m.InvoiceID), InvoiceNumber: m.InvoiceNumber, CreditNote: m.CreditNote,
		QuoteID: derefID(m.QuoteID), QuoteNumber: m.QuoteNumber, SalesOrderID: derefID(m.SalesOrderID), OrderNumber: m.OrderNumber,
		CustomerID: derefID(m.CustomerID), CustomerName: m.CustomerName, SentBy: m.SentBy, MessageID: m.MessageID, Language: locale.Locale(m.Language), CreatedAt: m.CreatedAt,
		Reads: readsOf(m.Reads),
	}
}

func (r *SentEmailRepo) Delete(ctx context.Context, ids []string) ([]string, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return nil, err
	}
	var deleted []sentEmailModel
	if err := tx.Raw(`WITH gone AS (DELETE FROM sent_emails WHERE id IN ? RETURNING id, tenant_id),
			reads AS (DELETE FROM sent_message_reads r USING gone WHERE r.tenant_id = gone.tenant_id AND r.sent_id = gone.id)
		SELECT id FROM gone`, ids).Scan(&deleted).Error; err != nil {
		return nil, fmt.Errorf("sentEmailRepo.Delete: %w", err)
	}
	out := make([]string, len(deleted))
	for i, m := range deleted {
		out[i] = m.ID
	}
	return out, nil
}

func (r *SentEmailRepo) DeleteForCustomer(ctx context.Context, customerID string) (int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	if _, err := uuid.Parse(customerID); err != nil {
		return 0, nil
	}
	n, err := deleteWithReads(tx, `customer_id = ?`, customerID)
	if err != nil {
		return 0, fmt.Errorf("sentEmailRepo.DeleteForCustomer: %w", err)
	}
	return n, nil
}

func (r *SentEmailRepo) DeleteBefore(ctx context.Context, cutoff time.Time) (int, error) {
	tx, err := r.tx(ctx)
	if err != nil {
		return 0, err
	}
	n, err := deleteWithReads(tx, `tenant_id = NULLIF(?, '')::uuid AND created_at < ?`, tenant.IDFromContext(ctx), cutoff)
	if err != nil {
		return 0, fmt.Errorf("sentEmailRepo.DeleteBefore: %w", err)
	}
	return n, nil
}

// deleteWithReads deletes the saved messages where says, with their
// reads (who they went to goes with them), and counts them.
func deleteWithReads(tx *gorm.DB, where string, args ...any) (int, error) {
	var n []int
	err := tx.Raw(`WITH gone AS (DELETE FROM sent_emails WHERE `+where+` RETURNING id, tenant_id),
			reads AS (DELETE FROM sent_message_reads r USING gone WHERE r.tenant_id = gone.tenant_id AND r.sent_id = gone.id)
		SELECT count(*) FROM gone`, args...).Scan(&n).Error
	if err != nil || len(n) == 0 {
		return 0, err
	}
	return n[0], nil
}

func optionalID(id string) *string {
	if id == "" {
		return nil
	}
	return &id
}

func derefID(id *string) string {
	if id == nil {
		return ""
	}
	return *id
}

// escapeLike makes a search term match literally inside ILIKE '%...%'
// (backslash is Postgres' default LIKE escape).
func escapeLike(s string) string {
	return strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s)
}
