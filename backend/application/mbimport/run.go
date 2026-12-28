package mbimport

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// errOutOfTime ends a run whose budget is spent; the step goes on next run.
var errOutOfTime = errors.New("out of time for this run")

// batch is how many records a step takes in before it saves its progress:
// the most one synchronization request returns.
const batch = 100

// Link kinds: what a Moneybird record became here.
const (
	linkLedgerAccount = "ledger_account"
	linkTaxRate       = "tax_rate"
	linkCustomer      = mbimport.PartyCustomer
	linkSupplier      = mbimport.PartySupplier
	linkSalesInvoice  = "sales_invoice"
	linkExternalSale  = "external_sales_invoice"
	linkPurchase      = "purchase"
	linkFinancial     = "financial_account"
	linkMutation      = "financial_mutation"
	linkAsset         = "asset"
	// The marks of records taken in the way this importer books them:
	// purchases with their lines' categories and payments from elsewhere,
	// bank transactions with what they paid, assets with their accounts
	// and first month. A record linked but not marked came in with an
	// earlier importer and is put right (stepOne.again).
	markPurchase = "purchase_booked"
	markMutation = "financial_mutation_matched"
	markAsset    = "asset_booked"
	// linkOriginal marks a sales invoice whose PDF came in (or that
	// Moneybird has none for).
	linkOriginal = "original"
)

// run is one scheduler run on a job.
type run struct {
	s        *Service
	job      *mbimport.Job
	reader   Reader
	deadline time.Time

	chart []ledger.Account
	codes []vat.Code
	home  string
	// contacts read along with the documents of a batch, by id, so a
	// document's contact needs no request of its own.
	contacts map[mbimport.ID]mbimport.Contact
	// known are the customers and suppliers here, by kind, read once per
	// run and kept up to date with those the run adds: matching a contact
	// needs no read of them all.
	known map[string][]mbimport.Known
	// shopCurrency is the shop's own currency, read once.
	shopCurrency string
	// orders are the shop's orders invoices' references name, by key
	// (invoices.OrderKeyOf), read a batch at a time.
	orders map[string]OrderMatch
	// existingSales are the invoices stored already that the sales
	// invoices of the batch are, by their id (withExistingSales).
	existingSales map[mbimport.ID]ExistingSale
	// existingTxs are the rows on the accounts already, from a bank
	// connection or a statement file, that the bank transactions of the
	// batch are, by their id (existingTransactions).
	existingTxs map[mbimport.ID]string
	// ledger are Moneybird's ledger accounts, read once when an asset
	// needs them.
	ledger []mbimport.LedgerAccount
}

// foreign says a currency is not the shop's own.
func (r *run) foreign(ctx context.Context, currency string) (bool, error) {
	if r.shopCurrency == "" {
		c, err := r.s.d.Targets.ShopCurrency(ctx)
		if err != nil {
			return false, err
		}
		r.shopCurrency = strings.ToUpper(c)
	}
	return !strings.EqualFold(currency, r.shopCurrency), nil
}

// bookedRate is the rate Moneybird booked a document in another currency
// at, read from its total in both currencies; nil in the shop's own.
func (r *run) bookedRate(ctx context.Context, currency string, total, base mbimport.Decimal) (*int64, error) {
	if foreign, err := r.foreign(ctx, currency); err != nil || !foreign {
		return nil, err
	}
	if m, ok := mbimport.RateMicros(total, base); ok {
		return &m, nil
	}
	return nil, nil
}

// keepPaymentRate keeps the rate of a payment in another currency on its
// day, as Moneybird booked it, so the payment books here too.
func (r *run) keepPaymentRate(ctx context.Context, currency string, p mbimport.Payment, on time.Time) error {
	if foreign, err := r.foreign(ctx, currency); err != nil || !foreign {
		return err
	}
	if m, ok := mbimport.RateMicros(p.Price, p.PriceBase); ok {
		return r.s.d.Targets.KeepRate(ctx, currency, on, m)
	}
	return nil
}

func (r *run) admin() string { return r.job.AdministrationID }

// in runs f in the shop's transaction (for the store, which needs RLS).
func (r *run) in(ctx context.Context, f func(ctx context.Context) error) error {
	return tenant.WithTenant(ctx, r.s.d.DB, f)
}

func (r *run) target(ctx context.Context, kind string, source mbimport.ID) (string, bool, error) {
	if source == "" {
		return "", false, nil
	}
	var id string
	var ok bool
	err := r.in(ctx, func(ctx context.Context) error {
		var err error
		id, ok, err = r.s.d.Store.Target(ctx, r.admin(), kind, source)
		return err
	})
	return id, ok, err
}

func (r *run) link(ctx context.Context, kind string, source mbimport.ID, target string) error {
	return r.in(ctx, func(ctx context.Context) error {
		return r.s.d.Store.SaveLink(ctx, r.admin(), mbimport.Link{Kind: kind, SourceID: source, TargetID: target})
	})
}

// linkParty ties a contact to its customer or supplier, saying whether it
// was merged into one already here.
func (r *run) linkParty(ctx context.Context, kind string, source mbimport.ID, target string, merged bool) error {
	return r.in(ctx, func(ctx context.Context) error {
		return r.s.d.Store.SaveLink(ctx, r.admin(), mbimport.Link{Kind: kind, SourceID: source, TargetID: target, Merged: merged})
	})
}

func (r *run) problem(ctx context.Context, step string, source mbimport.ID, msg string) error {
	return r.in(ctx, func(ctx context.Context) error {
		return r.s.d.Store.AddProblem(ctx, r.job.ID, mbimport.Problem{Step: step, SourceID: source, Message: msg, At: r.s.d.Now().UTC()})
	})
}

// note records what the import set up for the shop; it is not a problem.
func (r *run) note(ctx context.Context, step string, source mbimport.ID, msg string) error {
	return r.in(ctx, func(ctx context.Context) error {
		return r.s.d.Store.AddProblem(ctx, r.job.ID, mbimport.Problem{Step: step, SourceID: source, Message: msg, At: r.s.d.Now().UTC(), Note: true})
	})
}

// checkpoint saves the progress so far and ends the run once its budget
// is spent.
func (r *run) checkpoint(ctx context.Context) error {
	if err := r.s.save(ctx, r.job, false); err != nil {
		return err
	}
	if !r.s.d.Now().Before(r.deadline) {
		return errOutOfTime
	}
	return nil
}

// step runs the step under way to its end.
func (r *run) step(ctx context.Context) error {
	if err := r.load(ctx); err != nil {
		return err
	}
	switch r.job.Current().Kind {
	case mbimport.StepLedgerAccounts:
		if err := r.ensureChart(ctx); err != nil {
			return err
		}
		return r.listed(ctx, "ledger_accounts", linkLedgerAccount, stepOne{one: r.ledgerAccount})
	case mbimport.StepTaxRates:
		return r.listed(ctx, "tax_rates", linkTaxRate, stepOne{one: r.taxRate})
	case mbimport.StepSalesInvoices:
		return r.synced(ctx, "sales_invoices", linkSalesInvoice,
			r.withExistingSales(saleCandidate, r.withOrders(r.withContacts(linkCustomer, r.salesInvoice))))
	case mbimport.StepExternalSalesInvoices:
		// Its default list leaves out some sales of earlier years.
		s := r.withExistingSales(externalSaleCandidate, r.withOrders(r.withContacts(linkCustomer, r.externalSale)))
		s.allYears = true
		return r.synced(ctx, "external_sales_invoices", linkExternalSale, s)
	case mbimport.StepPurchaseInvoices:
		return r.synced(ctx, "documents/purchase_invoices", linkPurchase,
			r.purchaseStep(r.withContacts(linkSupplier, r.purchase("purchase_invoice", "documents/purchase_invoices"))))
	case mbimport.StepReceipts:
		return r.synced(ctx, "documents/receipts", linkPurchase,
			r.purchaseStep(r.withContacts(linkSupplier, r.purchase("receipt", "documents/receipts"))))
	case mbimport.StepContacts:
		return r.synced(ctx, "contacts", "", stepOne{one: r.contact})
	case mbimport.StepFinancialAccounts:
		return r.listed(ctx, "financial_accounts", linkFinancial, stepOne{one: r.financialAccount})
	case mbimport.StepFinancialMutations:
		return r.synced(ctx, "financial_mutations", linkMutation, stepOne{one: r.mutation, before: r.existingTransactions,
			mark: markMutation, again: r.matchAgain, allYears: true})
	case mbimport.StepAssets:
		return r.listed(ctx, "assets", linkAsset, stepOne{one: r.asset, mark: markAsset, again: r.assetAgain})
	case mbimport.StepJournalDocuments:
		return r.synced(ctx, "documents/general_journal_documents", linkJournalDocument, stepOne{one: r.journalDocument})
	case mbimport.StepOriginals:
		return r.originals(ctx)
	}
	return nil
}

// ensureChart sets up the chart of a shop that has none: Moneybird's
// ledger accounts then come in as its accounts, linked to the role
// accounts where they are the same.
func (r *run) ensureChart(ctx context.Context) error {
	created, err := r.s.d.Targets.SetUpChart(ctx)
	if err != nil || !created {
		return err
	}
	r.chart, _, err = r.s.d.Targets.Chart(ctx)
	return err
}

// load reads the shop's chart and VAT codes, which steps map to.
func (r *run) load(ctx context.Context) error {
	var err error
	if r.chart, _, err = r.s.d.Targets.Chart(ctx); err != nil {
		return err
	}
	r.codes, r.home, err = r.s.d.Targets.VATCodes(ctx)
	return err
}

// importOne takes one record in and returns what it became; "" when it is
// skipped on purpose (a draft invoice).
type importOne func(ctx context.Context, raw json.RawMessage) (string, error)

// stepOne is how a step takes in its records: before is called with each
// batch first (nil for none).
type stepOne struct {
	before func(ctx context.Context, raws []json.RawMessage) error
	one    importOne
	// mark, when set, links a record taken in fully as well as kind: a
	// record linked as kind but not mark is read again and passed to
	// again with what it became, to be put right; then it is marked.
	mark  string
	again func(ctx context.Context, raw json.RawMessage, target string) error
	// allYears reads the records of every year (SyncPeriods): Moneybird
	// leaves earlier years' records of some kinds out of its default list.
	allYears bool
}

// withContacts reads, before each batch of documents, the contacts they
// name that are neither written into them nor taken in yet: one request
// for up to a batch of them, rather than one per document.
func (r *run) withContacts(kind string, one importOne) stepOne {
	return stepOne{one: one, before: func(ctx context.Context, raws []json.RawMessage) error {
		var want []mbimport.ID
		seen := map[mbimport.ID]bool{}
		for _, raw := range raws {
			var d struct {
				ContactID *mbimport.ID      `json:"contact_id"`
				Contact   *mbimport.Contact `json:"contact"`
			}
			if err := json.Unmarshal(raw, &d); err != nil {
				continue
			}
			id := mbimport.Ref(d.ContactID)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			if d.Contact != nil && d.Contact.ID == id {
				r.keepContact(*d.Contact)
				continue
			}
			if _, ok := r.contacts[id]; ok {
				continue
			}
			if _, ok, err := r.target(ctx, kind, id); err != nil {
				return err
			} else if !ok {
				want = append(want, id)
			}
		}
		if len(want) == 0 {
			return nil
		}
		got, err := r.reader.FetchByIDs(ctx, r.admin(), "contacts", want)
		if err != nil {
			return err
		}
		for _, raw := range got {
			var c mbimport.Contact
			if err := json.Unmarshal(raw, &c); err == nil && c.ID != "" {
				r.keepContact(c)
			}
		}
		return nil
	}}
}

// withOrders reads, before each batch of invoices, the shop's orders their
// references name: one query for the batch, rather than one per invoice.
func (r *run) withOrders(s stepOne) stepOne {
	return stepOne{one: s.one, before: func(ctx context.Context, raws []json.RawMessage) error {
		var keys []string
		for _, raw := range raws {
			var d struct {
				Reference *string `json:"reference"`
				Number    *string `json:"invoice_id"`
			}
			if err := json.Unmarshal(raw, &d); err != nil {
				continue
			}
			// Its reference names the order, else its number may be the
			// order's (numberedAsOrder).
			k, ok := invoices.OrderKeyOf(mbimport.Text(d.Reference))
			if !ok {
				k, ok = invoices.OrderKeyOf(mbimport.Text(d.Number))
			}
			if ok {
				if _, known := r.orders[k]; !known && !slices.Contains(keys, k) {
					keys = append(keys, k)
				}
			}
		}
		if len(keys) > 0 {
			found, err := r.s.d.Targets.OrdersByKeys(ctx, keys)
			if err != nil {
				return err
			}
			if r.orders == nil {
				r.orders = map[string]OrderMatch{}
			}
			for k, m := range found {
				r.orders[k] = m
			}
		}
		if s.before != nil {
			return s.before(ctx, raws)
		}
		return nil
	}}
}

// orderOf is the shop's order an invoice's reference names (nil for none),
// or the invoice that order has already: the invoice is then linked to it
// and not booked again. A number several orders have links none; both are
// noted.
func (r *run) orderOf(ctx context.Context, step string, source mbimport.ID, reference string) (*string, string, error) {
	key, ok := invoices.OrderKeyOf(reference)
	if !ok {
		return nil, "", nil
	}
	m, ok := r.orders[key]
	switch {
	case !ok:
		return nil, "", nil
	case m.Several:
		return nil, "", r.note(ctx, step, source, fmt.Sprintf("several orders here have the number %q; recorded without linking it to one", key))
	case m.InvoiceID != "":
		return nil, m.InvoiceID, r.note(ctx, step, source, fmt.Sprintf("order %q is invoiced here already; linked to that invoice, not booked again", key))
	}
	return &m.OrderID, "", nil
}

// numberedAsOrder is the invoice here of the order an invoice without an
// order reference is numbered as -- a sale the shop's order rules
// invoiced under its own number -- when it is the same sale: the same
// currency and total. "" for none; then it is noted.
func (r *run) numberedAsOrder(ctx context.Context, step string, source mbimport.ID, reference, number, currency string, total mbimport.Decimal) (string, error) {
	if _, named := invoices.OrderKeyOf(reference); named {
		return "", nil
	}
	key, ok := invoices.OrderKeyOf(number)
	if !ok {
		return "", nil
	}
	m, ok := r.orders[key]
	if !ok || m.Several || m.InvoiceID == "" || total == "" {
		return "", nil
	}
	gross, err := mbimport.Minor(total)
	if err != nil || gross != m.InvoiceGrossMinor || !strings.EqualFold(currency, m.InvoiceCurrency) {
		return "", nil
	}
	return m.InvoiceID, r.note(ctx, step, source, fmt.Sprintf("numbered as order %q, which is invoiced here already with the same total; linked to that invoice, not booked again", key))
}

// invoiced marks an order invoiced by an invoice just taken in, so a second
// invoice in Moneybird for it is linked, not booked again.
func (r *run) invoiced(reference, invoiceID string, order *string) {
	if order == nil {
		return
	}
	if key, ok := invoices.OrderKeyOf(reference); ok {
		r.orders[key] = OrderMatch{OrderID: *order, InvoiceID: invoiceID}
	}
}

func (r *run) keepContact(c mbimport.Contact) {
	if r.contacts == nil {
		r.contacts = map[mbimport.ID]mbimport.Contact{}
	}
	r.contacts[c.ID] = c
}

func idOf(raw json.RawMessage) mbimport.ID {
	var v struct {
		ID mbimport.ID `json:"id"`
	}
	_ = json.Unmarshal(raw, &v)
	return v.ID
}

// recordError tells a record Moneybird has but the shop refuses (a
// checked rule, an amount that cannot be read) from a failure of the run.
func recordError(err error) bool {
	var coded *errs.Coded
	return errors.As(err, &coded) && !errors.Is(err, mbimport.ErrTokenRejected)
}

// take imports raws one by one: a record linked before is put right
// (s.again), any other taken in (s.one). A record the shop refuses is
// kept as a problem and counted as failed; any other error ends the run.
func (r *run) take(ctx context.Context, kind string, raws []json.RawMessage, s stepOne) error {
	p := r.job.Current()
	for _, raw := range raws {
		id := idOf(raw)
		target, linked, err := "", false, error(nil)
		if s.mark != "" {
			target, linked, err = r.target(ctx, kind, id)
			if err != nil {
				return err
			}
		}
		if linked {
			err = s.again(ctx, raw, target)
		} else {
			target, err = s.one(ctx, raw)
		}
		switch {
		case err != nil && recordError(err):
			p.Failed++
			if err := r.problem(ctx, p.Kind, id, err.Error()); err != nil {
				return err
			}
			continue
		case err != nil:
			return err
		}
		if target != "" && kind != "" && !linked {
			if err := r.link(ctx, kind, id, target); err != nil {
				return err
			}
		}
		if target != "" && s.mark != "" {
			if err := r.link(ctx, s.mark, id, target); err != nil {
				return err
			}
		}
		p.Done++
	}
	return nil
}

// taken says a record needs nothing more: linked as kind, and marked when
// the step marks.
func (r *run) taken(ctx context.Context, kind string, s stepOne, source mbimport.ID) (bool, error) {
	if s.mark != "" {
		_, ok, err := r.target(ctx, s.mark, source)
		return ok, err
	}
	if kind == "" {
		return false, nil
	}
	_, ok, err := r.target(ctx, kind, source)
	return ok, err
}

// listed imports a list Moneybird pages through.
func (r *run) listed(ctx context.Context, path, kind string, s stepOne) error {
	raws, err := r.reader.List(ctx, r.admin(), path)
	if err != nil {
		return err
	}
	p := r.job.Current()
	p.Total, p.Done, p.Failed = len(raws), 0, 0
	var todo []json.RawMessage
	for _, raw := range raws {
		if ok, err := r.taken(ctx, kind, s, idOf(raw)); err != nil {
			return err
		} else if ok {
			p.Done++
			continue
		}
		todo = append(todo, raw)
	}
	for start := 0; start < len(todo); start += batch {
		if err := r.take(ctx, kind, todo[start:min(start+batch, len(todo))], s); err != nil {
			return err
		}
		if err := r.checkpoint(ctx); err != nil {
			return err
		}
	}
	return nil
}

// synced imports a kind through Moneybird's synchronization: every id
// first, then the records not taken in yet, a batch at a time. With kind
// "" (contacts) one decides itself what is new.
func (r *run) synced(ctx context.Context, path, kind string, s stepOne) error {
	versions, err := r.syncIDs(ctx, path, s.allYears)
	if err != nil {
		return err
	}
	p := r.job.Current()
	p.Total, p.Done, p.Failed = len(versions), 0, 0
	var todo []mbimport.ID
	for _, v := range versions {
		if ok, err := r.taken(ctx, kind, s, v.ID); err != nil {
			return err
		} else if ok {
			p.Done++
			continue
		}
		todo = append(todo, v.ID)
	}
	if err := r.checkpoint(ctx); err != nil {
		return err
	}
	for start := 0; start < len(todo); start += batch {
		raws, err := r.reader.FetchByIDs(ctx, r.admin(), path, todo[start:min(start+batch, len(todo))])
		if err != nil {
			return err
		}
		if s.before != nil {
			if err := s.before(ctx, raws); err != nil {
				return err
			}
		}
		if err := r.take(ctx, kind, raws, s); err != nil {
			return err
		}
		if err := r.checkpoint(ctx); err != nil {
			return err
		}
	}
	return nil
}

// syncIDs lists the records of a kind; allYears reads them a period of
// years at a time (SyncPeriods), newest first, up to the first period
// with none.
func (r *run) syncIDs(ctx context.Context, path string, allYears bool) ([]mbimport.Version, error) {
	if !allYears {
		return r.reader.SyncIDs(ctx, r.admin(), path)
	}
	var out []mbimport.Version
	seen := map[mbimport.ID]bool{}
	for _, period := range mbimport.SyncPeriods(r.s.d.Now().UTC().Year()) {
		got, err := r.reader.SyncIDsIn(ctx, r.admin(), path, period)
		if err != nil {
			return nil, err
		}
		if len(got) == 0 {
			break
		}
		for _, v := range got {
			if !seen[v.ID] {
				seen[v.ID] = true
				out = append(out, v)
			}
		}
	}
	return out, nil
}

func (r *run) ledgerAccount(ctx context.Context, raw json.RawMessage) (string, error) {
	var a mbimport.LedgerAccount
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", errNotReadable
	}
	if id, ok := mbimport.MatchAccount(r.chart, a); ok {
		return id, nil
	}
	t, ok := mbimport.LedgerType(a.AccountType)
	if !ok {
		// A bank account's own ledger account: the financial account step
		// gives the bank account one.
		return "", nil
	}
	acc := mbimport.NewAccount(r.chart, a, t)
	id, err := r.s.d.Targets.AddAccount(ctx, acc)
	if err != nil {
		return "", err
	}
	acc.ID = id
	r.chart = append(r.chart, acc)
	return id, nil
}

var (
	errNotReadable         = errs.New("MONEYBIRD_IMPORT_NOT_READABLE", "the record could not be read")
	errNoVATCode           = errs.New("MONEYBIRD_IMPORT_NO_VAT_CODE", "the shop has no VAT code with this rate; add one and resume")
	errNoAssetLedger       = errs.New("MONEYBIRD_IMPORT_NO_ASSET_ACCOUNT", "the asset's ledger account did not come in")
	errNoPlan              = errs.New("MONEYBIRD_IMPORT_NO_DEPRECIATION_PLAN", "the asset has no depreciation plan; add it by hand")
	errNoBookingAccount    = errs.New("MONEYBIRD_IMPORT_NO_BOOKING_ACCOUNT", "the ledger account it was booked on did not come in; match it by hand")
	errNoVATPaidAccount    = errs.New("MONEYBIRD_IMPORT_NO_VAT_PAID_ACCOUNT", "the chart has no account for VAT paid; match the VAT return's payment by hand")
	errPaidDocumentMissing = errs.New("MONEYBIRD_IMPORT_PAID_DOCUMENT_MISSING", "the document it paid did not come in; match it by hand")
)

func (r *run) taxRate(ctx context.Context, raw json.RawMessage) (string, error) {
	var t mbimport.TaxRate
	if err := json.Unmarshal(raw, &t); err != nil {
		return "", errNotReadable
	}
	id, ambiguous, ok := mbimport.MatchVATCode(r.codes, t, r.home)
	if !ok {
		return r.addVATCode(ctx, t)
	}
	if ambiguous {
		for _, c := range r.codes {
			if c.ID == id {
				msg := fmt.Sprintf("several VAT codes fit %s; %q was taken, check its lines", mbimport.DescribeRate(t), c.Name)
				if err := r.problem(ctx, mbimport.StepTaxRates, t.ID, msg); err != nil {
					return "", err
				}
			}
		}
	}
	return id, nil
}

// addVATCode adds the code a Moneybird rate needs and the shop lacks, and
// notes it for the owner.
func (r *run) addVATCode(ctx context.Context, t mbimport.TaxRate) (string, error) {
	code, ok := mbimport.MissingCode(t, r.home)
	if !ok {
		return "", errs.New(errNoVATCode.Code(), fmt.Sprintf("the shop has no VAT code for %s and it could not be added; add one and resume", mbimport.DescribeRate(t)))
	}
	id, err := r.s.d.Targets.AddVATCode(ctx, code)
	if err != nil {
		return "", err
	}
	code.ID = id
	r.codes = append(r.codes, code)
	return id, r.note(ctx, mbimport.StepTaxRates, t.ID, "created VAT code "+mbimport.DescribeRate(t))
}

// account is the shop's account a Moneybird ledger account became, when
// takes says it may be used; nil otherwise.
func (r *run) account(ctx context.Context, source *mbimport.ID, takes func(ledger.Account) bool) (*string, error) {
	id, ok, err := r.target(ctx, linkLedgerAccount, mbimport.Ref(source))
	if err != nil || !ok {
		return nil, err
	}
	for _, a := range r.chart {
		if a.ID == id && takes(a) {
			return &id, nil
		}
	}
	return nil, nil
}

// salesLine: a sales line books on turnover; another category takes the
// invoice's default.
func salesLine(a ledger.Account) bool { return a.Type == ledger.Revenue }

// paidFrom is the account a payment that did not pass the bank was booked
// on, when it is one to book it on here too (mbimport.PaidElsewhere); nil
// waits on the suspense account for its bank transaction.
func (r *run) paidFrom(ctx context.Context, p mbimport.Payment) (*string, error) {
	if mbimport.Ref(p.FinancialMutationID) != "" {
		return nil, nil
	}
	return r.account(ctx, p.LedgerAccountID, mbimport.PaidElsewhere)
}

func (r *run) lines(ctx context.Context, details []mbimport.Detail, takes func(ledger.Account) bool) ([]Line, error) {
	var out []Line
	for _, d := range details {
		qty, err := mbimport.Milli(d.AmountDecimal)
		if err != nil {
			return nil, err
		}
		price, err := mbimport.Minor(d.Price)
		if err != nil {
			return nil, err
		}
		exact, err := mbimport.E4(d.Price)
		if err != nil {
			return nil, err
		}
		l := Line{Description: mbimport.Text(d.Description), QuantityMilli: qty, UnitPriceMinor: price, UnitPriceE4: exact}
		if l.Description == "" {
			l.Description = "-"
		}
		if code, ok, err := r.target(ctx, linkTaxRate, mbimport.Ref(d.TaxRateID)); err != nil {
			return nil, err
		} else if ok {
			l.VATCodeID = &code
		}
		if l.LedgerAccountID, err = r.account(ctx, d.LedgerAccountID, takes); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, nil
}

// saleLines are a sales document's lines with the amounts Moneybird
// charged on each (mbimport.Charged.Charges), and those amounts' check
// against its total.
func (r *run) saleLines(ctx context.Context, c mbimport.Charged) ([]Line, mbimport.Charges, error) {
	lines, err := r.lines(ctx, c.Details, salesLine)
	if err != nil {
		return nil, mbimport.Charges{}, err
	}
	c.Rates = make([]int, len(lines))
	for i, l := range lines {
		c.Rates[i] = r.rateOf(l.VATCodeID)
	}
	got, err := c.Charges()
	if err != nil {
		return nil, mbimport.Charges{}, err
	}
	for i := range lines {
		net, vat := got.Lines[i].Net, got.Lines[i].VAT
		lines[i].NetMinor, lines[i].VATMinor = &net, &vat
	}
	return lines, got, nil
}

// rateOf is a VAT code's rate in basis points; 0 for none.
func (r *run) rateOf(code *string) int {
	if code == nil {
		return 0
	}
	for _, c := range r.codes {
		if c.ID == *code {
			return c.RateBasisPoints
		}
	}
	return 0
}

// checkCharged lists a sales document whose lines do not come to its
// total in Moneybird: it came in, to be checked.
func (r *run) checkCharged(ctx context.Context, step string, source mbimport.ID, got mbimport.Charges) error {
	if !got.Differs() {
		return nil
	}
	return r.problem(ctx, step, source, got.Difference()+"; check the invoice")
}

// party is the customer or supplier a contact is here, made when needed.
func (r *run) party(ctx context.Context, contact mbimport.ID, kind string) (*string, error) {
	if contact == "" {
		return nil, nil
	}
	if id, ok, err := r.target(ctx, kind, contact); err != nil {
		return nil, err
	} else if ok {
		return &id, nil
	}
	c, ok := r.contacts[contact]
	if !ok {
		raw, err := r.reader.Get(ctx, r.admin(), "contacts/"+string(contact))
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &c); err != nil {
			return nil, errNotReadable
		}
	}
	id, err := r.partyOf(ctx, contact, mbimport.PartyOf(c), kind)
	if err != nil {
		return nil, err
	}
	return &id, nil
}

// partyOf takes a contact in as a customer or supplier and links it: merged
// into the record here with the same VAT, KVK, email or phone, held for
// review when only the company name is the same, else added.
func (r *run) partyOf(ctx context.Context, source mbimport.ID, p mbimport.Party, kind string) (string, error) {
	held, err := r.held(ctx, kind, source)
	if err != nil {
		return "", err
	}
	if held != nil {
		if held.Pending() {
			return "", mbimport.ErrNeedsReview
		}
		delete(r.known, kind)
		return carryOut(ctx, r.s.d.Targets, r.s.d.Store, r.in, r.admin(), *held)
	}
	list, err := r.knownOf(ctx, kind)
	if err != nil {
		return "", err
	}
	m, ok := p.Match(list)
	switch {
	case ok && m.By.Automatic():
		if err := merge(ctx, r.s.d.Targets, kind, m.ID, p); err != nil {
			return "", err
		}
		return m.ID, r.linkParty(ctx, kind, source, m.ID, true)
	case ok:
		rv := mbimport.NewReview(kind, source, m.ID, p, r.s.d.Now().UTC())
		if err := r.in(ctx, func(ctx context.Context) error { return r.s.d.Store.AddReview(ctx, r.admin(), rv) }); err != nil {
			return "", err
		}
		return "", mbimport.ErrNeedsReview
	}
	id, err := create(ctx, r.s.d.Targets, kind, p)
	if err != nil {
		return "", err
	}
	r.known[kind] = append(r.known[kind], mbimport.Known{ID: id, Name: p.Name(), Email: p.Email, Phone: p.Phone,
		VATNumber: p.VATNumber, KVKNumber: p.KVKNumber, IBAN: p.IBAN, PostalCode: p.PostalCode, City: p.City})
	return id, r.linkParty(ctx, kind, source, id, false)
}

// knownOf are the customers or suppliers here, read on first use.
func (r *run) knownOf(ctx context.Context, kind string) ([]mbimport.Known, error) {
	if list, ok := r.known[kind]; ok {
		return list, nil
	}
	read := r.s.d.Targets.Customers
	if kind == linkSupplier {
		read = r.s.d.Targets.Suppliers
	}
	list, err := read(ctx)
	if err != nil {
		return nil, err
	}
	if r.known == nil {
		r.known = map[string][]mbimport.Known{}
	}
	r.known[kind] = list
	return list, nil
}

// held is the contact's review as kind; nil when none.
func (r *run) held(ctx context.Context, kind string, source mbimport.ID) (*mbimport.Review, error) {
	var out *mbimport.Review
	err := r.in(ctx, func(ctx context.Context) error {
		rv, err := r.s.d.Store.Review(ctx, r.admin(), kind, source)
		switch {
		case err == nil:
			out = rv
		case !errors.Is(err, mbimport.ErrNotFound):
			return err
		}
		return nil
	})
	return out, err
}

func merge(ctx context.Context, t Targets, kind, id string, p mbimport.Party) error {
	if kind == linkSupplier {
		return t.MergeSupplier(ctx, id, p)
	}
	return t.MergeCustomer(ctx, id, p)
}

func create(ctx context.Context, t Targets, kind string, p mbimport.Party) (string, error) {
	if kind == linkSupplier {
		return t.CreateSupplier(ctx, p)
	}
	return t.CreateCustomer(ctx, p)
}

// carryOut takes a decided contact in as the owner chose, and links it.
func carryOut(ctx context.Context, t Targets, store mbimport.Store, in func(context.Context, func(context.Context) error) error,
	admin string, rv mbimport.Review) (string, error) {
	id, merged := rv.CandidateID, rv.Decision == mbimport.DecideMerge
	var err error
	if merged {
		err = merge(ctx, t, rv.Kind, id, rv.Party)
	} else {
		id, err = create(ctx, t, rv.Kind, rv.Party)
	}
	if err != nil {
		return "", err
	}
	return id, in(ctx, func(ctx context.Context) error {
		return store.SaveLink(ctx, admin, mbimport.Link{Kind: rv.Kind, SourceID: rv.SourceID, TargetID: id, Merged: merged})
	})
}

func optDate(s *string) (*time.Time, error) {
	if mbimport.Text(s) == "" {
		return nil, nil
	}
	d, err := mbimport.Date(*s)
	return &d, err
}

func currency(s *string) string {
	if c := strings.ToUpper(mbimport.Text(s)); c != "" {
		return c
	}
	return "EUR"
}

func (r *run) salesInvoice(ctx context.Context, raw json.RawMessage) (string, error) {
	var inv mbimport.SalesInvoice
	if err := json.Unmarshal(raw, &inv); err != nil {
		return "", errNotReadable
	}
	if !inv.Sent() {
		return "", nil
	}
	date, err := mbimport.Date(mbimport.Text(inv.InvoiceDate))
	if err != nil {
		return "", err
	}
	due, err := optDate(inv.DueDate)
	if err != nil {
		return "", err
	}
	customer, err := r.party(ctx, mbimport.Ref(inv.ContactID), linkCustomer)
	if err != nil {
		return "", err
	}
	pricesInclTax := inv.PricesAreInclTax != nil && *inv.PricesAreInclTax
	lines, charges, err := r.saleLines(ctx, mbimport.Charged{Details: inv.Details, TaxTotals: inv.TaxTotals,
		PricesIncludeTax: pricesInclTax, Discount: inv.Discount, TotalInclTax: inv.Total})
	if err != nil {
		return "", err
	}
	in := SalesInvoice{CustomerID: customer, Number: mbimport.Text(inv.InvoiceID), Date: date, DueDate: due,
		Reference: mbimport.Text(inv.Reference), Currency: currency(inv.Currency), Lines: lines,
		PricesIncludeTax: pricesInclTax}
	order, existing, err := r.orderOf(ctx, mbimport.StepSalesInvoices, inv.ID, in.Reference)
	if err != nil {
		return "", err
	}
	if existing == "" && order == nil {
		if existing, err = r.numberedAsOrder(ctx, mbimport.StepSalesInvoices, inv.ID, in.Reference, in.Number, in.Currency, inv.Total); err != nil {
			return "", err
		}
	}
	if existing != "" {
		// Its PDF stays out too: the invoice here is the shop's own.
		return existing, r.link(ctx, linkOriginal, inv.ID, existing)
	}
	if e, ok := r.existingSales[inv.ID]; ok {
		return e.InvoiceID, r.linkSale(ctx, mbimport.StepSalesInvoices, inv.ID, in.Number, e, in.Currency, inv.Payments)
	}
	in.SalesOrderID = order
	if in.FXRateMicros, err = r.bookedRate(ctx, in.Currency, inv.Total, inv.TotalBase); err != nil {
		return "", err
	}
	// The PDF comes in at the end (StepOriginals): one request per
	// invoice would hold the books up for hours.
	id, err := r.s.d.Targets.RecordSalesInvoice(ctx, in)
	if err != nil {
		return "", err
	}
	r.invoiced(in.Reference, id, order)
	if err := r.checkCharged(ctx, mbimport.StepSalesInvoices, inv.ID, charges); err != nil {
		return "", err
	}
	return id, r.salePayments(ctx, mbimport.StepSalesInvoices, inv.ID, in.Currency, id, inv.Payments)
}

// salePayments records the payments Moneybird has on a sales invoice taken
// in; one that is refused is a problem, the invoice stays.
func (r *run) salePayments(ctx context.Context, step string, source mbimport.ID, cur, invoiceID string, payments []mbimport.Payment) error {
	for _, p := range payments {
		if p.Price.IsZero() {
			// Moneybird's mark on a 0.00 invoice; one here is paid as is.
			continue
		}
		pay, err := payment(p)
		if err == nil {
			pay.LedgerAccountID, err = r.paidFrom(ctx, p)
		}
		if err == nil {
			err = r.keepPaymentRate(ctx, cur, p, pay.Date)
		}
		if err == nil {
			pay.Administration = r.admin()
			err = r.s.d.Targets.RecordInvoicePayment(ctx, invoiceID, pay)
		}
		if err != nil {
			if !recordError(err) {
				return err
			}
			if err := r.problem(ctx, step, source, "a payment did not come in: "+err.Error()); err != nil {
				return err
			}
		}
	}
	return nil
}

// externalSale takes in a sale invoiced elsewhere (a till, a webshop) as an
// invoice recorded from elsewhere, numbered by its reference there.
func (r *run) externalSale(ctx context.Context, raw json.RawMessage) (string, error) {
	const step = mbimport.StepExternalSalesInvoices
	var e mbimport.ExternalSalesInvoice
	if err := json.Unmarshal(raw, &e); err != nil {
		return "", errNotReadable
	}
	if !e.Booked() {
		return "", r.note(ctx, step, e.ID, fmt.Sprintf("not finished in Moneybird (%s), so not in its books: left out", e.State))
	}
	date, err := mbimport.Date(mbimport.Text(e.Date))
	if err != nil {
		return "", err
	}
	due, err := optDate(e.DueDate)
	if err != nil {
		return "", err
	}
	if due != nil && due.Before(date) {
		due = nil
	}
	ref := mbimport.Text(e.Reference)
	order, existing, err := r.orderOf(ctx, step, e.ID, ref)
	if err != nil || existing != "" {
		return existing, err
	}
	if found, ok := r.existingSales[e.ID]; ok {
		return found.InvoiceID, r.linkSale(ctx, step, e.ID, ref, found, currency(e.Currency), e.Payments)
	}
	customer, err := r.party(ctx, mbimport.Ref(e.ContactID), linkCustomer)
	if err != nil {
		return "", err
	}
	pricesInclTax := e.PricesAreInclTax != nil && *e.PricesAreInclTax
	lines, charges, err := r.saleLines(ctx, mbimport.Charged{Details: e.Details, TaxTotals: e.TaxTotals,
		PricesIncludeTax: pricesInclTax, TotalInclTax: e.Total})
	if err != nil {
		return "", err
	}
	number := ref
	if number == "" {
		number = string(e.ID)
	}
	in := SalesInvoice{CustomerID: customer, Number: number, Date: date, DueDate: due, Reference: ref, Currency: currency(e.Currency),
		Lines: lines, PricesIncludeTax: pricesInclTax, SalesOrderID: order}
	if in.FXRateMicros, err = r.bookedRate(ctx, in.Currency, e.Total, e.TotalBase); err != nil {
		return "", err
	}
	if in.Original, err = r.externalOriginal(ctx, e); err != nil {
		return "", err
	}
	id, err := r.s.d.Targets.RecordSalesInvoice(ctx, in)
	if errors.Is(err, invoices.ErrExternalNumberTaken) {
		// Two sales with one reference (a till that sent it twice): both
		// are in Moneybird's books, so both come in, told apart by id.
		in.Number = fmt.Sprintf("%s (%s)", number, e.ID)
		if id, err = r.s.d.Targets.RecordSalesInvoice(ctx, in); err == nil {
			err = r.note(ctx, step, e.ID, fmt.Sprintf("another invoice has the number %q; this one is %q", number, in.Number))
		}
	}
	if err != nil {
		return "", err
	}
	r.invoiced(ref, id, order)
	if err := r.checkCharged(ctx, step, e.ID, charges); err != nil {
		return "", err
	}
	return id, r.salePayments(ctx, step, e.ID, in.Currency, id, e.Payments)
}

// externalOriginal is the file kept with a sale invoiced elsewhere, as its
// original; nil for none. A file the shop can't keep, or more than one, is
// noted.
func (r *run) externalOriginal(ctx context.Context, e mbimport.ExternalSalesInvoice) (*File, error) {
	const step = mbimport.StepExternalSalesInvoices
	var files []File
	for _, a := range e.Attachments {
		data, _, err := r.reader.Download(ctx, r.admin(), "external_sales_invoices/"+string(e.ID)+"/attachments/"+string(a.ID)+"/download")
		if errors.Is(err, mbimport.ErrNotInMoneybird) {
			continue
		}
		if err != nil {
			return nil, err
		}
		got, kind, err := r.s.d.Targets.Unpack(a.Filename, a.ContentType, data)
		if err != nil {
			if err := r.problem(ctx, step, e.ID, fmt.Sprintf("file %q (%s) not taken: %s", a.Filename, kind, err.Error())); err != nil {
				return nil, err
			}
			continue
		}
		files = appendNew(files, got)
	}
	if len(files) == 0 {
		return nil, nil
	}
	if len(files) > 1 {
		if err := r.note(ctx, step, e.ID, fmt.Sprintf("%d files in Moneybird; the first is kept as the original", len(files))); err != nil {
			return nil, err
		}
	}
	return &files[0], nil
}

func payment(p mbimport.Payment) (Payment, error) {
	d, err := mbimport.Date(p.PaymentDate)
	if err != nil {
		return Payment{}, err
	}
	amount, err := mbimport.Minor(p.Price)
	return Payment{Date: d, AmountMinor: amount, SourceID: string(p.ID)}, err
}

func (r *run) purchase(kind, path string) importOne {
	return func(ctx context.Context, raw json.RawMessage) (string, error) {
		var doc mbimport.PurchaseDocument
		if err := json.Unmarshal(raw, &doc); err != nil {
			return "", errNotReadable
		}
		date, err := mbimport.Date(mbimport.Text(doc.Date))
		if err != nil {
			return "", err
		}
		due, err := optDate(doc.DueDate)
		if err != nil {
			return "", err
		}
		supplier, err := r.party(ctx, mbimport.Ref(doc.ContactID), linkSupplier)
		if err != nil {
			return "", err
		}
		lines, err := r.lines(ctx, doc.Details, mbimport.PurchaseLineAccount)
		if err != nil {
			return "", err
		}
		// Not processed in Moneybird yet ("new"), so not in its books: it
		// comes in to book here by hand.
		in := Purchase{Kind: kind, SupplierID: supplier, Reference: mbimport.Text(doc.Reference), Date: date, DueDate: due,
			Currency: currency(doc.Currency), Lines: lines, PricesIncludeTax: doc.PricesAreInclTax != nil && *doc.PricesAreInclTax,
			Unbooked: doc.State == "new"}
		if in.FXRateMicros, err = r.bookedRate(ctx, in.Currency, doc.Total, doc.TotalBase); err != nil {
			return "", err
		}
		for _, a := range doc.Attachments {
			data, _, err := r.reader.Download(ctx, r.admin(), path+"/"+string(doc.ID)+"/attachments/"+string(a.ID)+"/download")
			if errors.Is(err, mbimport.ErrNotInMoneybird) {
				continue
			}
			if err != nil {
				return "", err
			}
			// A file the shop can't keep stays out; the document still
			// comes in, and the problem names the file.
			files, kind, err := r.s.d.Targets.Unpack(a.Filename, a.ContentType, data)
			if err != nil {
				msg := fmt.Sprintf("file %q (%s) not taken: %s", a.Filename, kind, err.Error())
				if err := r.problem(ctx, r.job.Current().Kind, doc.ID, msg); err != nil {
					return "", err
				}
				continue
			}
			in.Files = appendNew(in.Files, files)
		}
		if total, err := mbimport.Minor(doc.Total); err == nil && doc.Total != "" {
			in.TotalMinor = &total
		}
		existing, err := r.s.d.Targets.ExistingPurchase(ctx, r.admin(), doc.ID, in)
		if err != nil {
			return "", err
		}
		if existing != "" {
			return existing, r.linkPurchase(ctx, doc, in, existing)
		}
		id, err := r.s.d.Targets.RecordPurchase(ctx, in)
		if err != nil {
			return "", err
		}
		if in.Unbooked {
			msg := "not processed in Moneybird yet, so not in its books: it came in unbooked; check it and book it here"
			if hasPayment(doc.Payments) {
				msg += "; its payments did not come in"
			}
			return id, r.note(ctx, r.job.Current().Kind, doc.ID, msg)
		}
		return id, r.purchasePayments(ctx, doc, in.Currency, id)
	}
}

// linkPurchase takes a purchase in onto the document already stored that
// it is (the same file uploaded or mailed, or the same supplier, number
// and total), rather than storing it twice; its payments come in unless
// the document has payments already.
func (r *run) linkPurchase(ctx context.Context, doc mbimport.PurchaseDocument, in Purchase, id string) error {
	step := r.job.Current().Kind
	linked, err := r.s.d.Targets.LinkPurchase(ctx, id, in)
	if err != nil {
		return err
	}
	msg := "the same document was here already (the same file, or the same supplier, number and total); linked to it, not stored again"
	switch {
	case !hasPayment(doc.Payments):
	case linked.Payments:
		msg += "; it has payments here already, so the payments of this one did not come in"
	case !linked.Booked:
		msg += "; it is not booked here, so its payments did not come in"
	}
	if err := r.note(ctx, step, doc.ID, msg); err != nil {
		return err
	}
	if linked.Payments || !linked.Booked {
		return nil
	}
	return r.purchasePayments(ctx, doc, in.Currency, id)
}

// purchasePayments records the purchase's payments on the document id; a
// payment the shop refuses is a problem, the rest still come in.
func (r *run) purchasePayments(ctx context.Context, doc mbimport.PurchaseDocument, currency, id string) error {
	for _, p := range doc.Payments {
		if p.Price.IsZero() {
			continue
		}
		pay, err := payment(p)
		if err == nil {
			pay.LedgerAccountID, err = r.paidFrom(ctx, p)
		}
		if err == nil {
			err = r.keepPaymentRate(ctx, currency, p, pay.Date)
		}
		if err == nil {
			pay.Administration = r.admin()
			err = r.s.d.Targets.RecordPurchasePayment(ctx, id, pay)
		}
		if err != nil {
			if !recordError(err) {
				return err
			}
			if err := r.problem(ctx, r.job.Current().Kind, doc.ID, "a payment did not come in: "+err.Error()); err != nil {
				return err
			}
		}
	}
	return nil
}

// purchaseStep marks the purchases taken in, and puts right those an
// earlier importer took in (purchaseAgain).
func (r *run) purchaseStep(s stepOne) stepOne {
	s.mark, s.again = markPurchase, r.purchaseAgain
	return s
}

// purchaseAgain puts right a purchase an earlier importer took in: its
// lines without a category get the one Moneybird booked them on (an
// asset, a prepayment, a debt), and its payments made from another
// account (a lease, a write-off) are booked there rather than waiting for
// a bank transaction. What was booked here since stays.
func (r *run) purchaseAgain(ctx context.Context, raw json.RawMessage, documentID string) error {
	var doc mbimport.PurchaseDocument
	if err := json.Unmarshal(raw, &doc); err != nil {
		return errNotReadable
	}
	if doc.State == "new" {
		return nil
	}
	// An earlier importer booked costs already; the rest it left out.
	notCost := func(a ledger.Account) bool {
		return mbimport.PurchaseLineAccount(a) && a.Type != ledger.Expenses && a.Type != ledger.CostOfSales
	}
	accounts := map[int]string{}
	for i, d := range doc.Details {
		acc, err := r.account(ctx, d.LedgerAccountID, notCost)
		if err != nil {
			return err
		}
		if acc != nil {
			accounts[i] = *acc
		}
	}
	if len(accounts) > 0 {
		if _, err := r.s.d.Targets.FillPurchaseCategories(ctx, documentID, accounts); err != nil {
			return err
		}
	}
	for _, p := range doc.Payments {
		if p.Price.IsZero() {
			continue
		}
		pay, err := payment(p)
		if err != nil {
			return err
		}
		if pay.LedgerAccountID, err = r.paidFrom(ctx, p); err != nil || pay.LedgerAccountID == nil {
			if err != nil {
				return err
			}
			continue
		}
		if _, err := r.s.d.Targets.BookPurchasePaymentOn(ctx, documentID, pay); err != nil {
			return err
		}
	}
	return nil
}

// originalsBatch is how many PDFs a run takes in before it saves its
// progress.
const originalsBatch = 20

// originals takes in the PDF of every sales invoice taken in, one request
// each; an invoice Moneybird has no PDF for is passed over.
func (r *run) originals(ctx context.Context) error {
	var links, done []mbimport.Link
	if err := r.in(ctx, func(ctx context.Context) error {
		var err error
		if links, err = r.s.d.Store.Links(ctx, r.admin(), linkSalesInvoice); err != nil {
			return err
		}
		done, err = r.s.d.Store.Links(ctx, r.admin(), linkOriginal)
		return err
	}); err != nil {
		return err
	}
	have := map[mbimport.ID]bool{}
	for _, l := range done {
		have[l.SourceID] = true
	}
	p := r.job.Current()
	p.Total, p.Done, p.Failed = len(links), 0, 0
	var todo []mbimport.Link
	for _, l := range links {
		if have[l.SourceID] {
			p.Done++
			continue
		}
		todo = append(todo, l)
	}
	for i, l := range todo {
		pdf, _, err := r.reader.Download(ctx, r.admin(), "sales_invoices/"+string(l.SourceID)+"/download_pdf")
		switch {
		case errors.Is(err, mbimport.ErrNotInMoneybird):
		case err != nil:
			return err
		default:
			if err := r.s.d.Targets.AttachInvoiceOriginal(ctx, l.TargetID, pdf); err != nil {
				if !recordError(err) {
					return err
				}
				p.Failed++
				if err := r.problem(ctx, mbimport.StepOriginals, l.SourceID, "the PDF did not come in: "+err.Error()); err != nil {
					return err
				}
				continue
			}
		}
		if err := r.link(ctx, linkOriginal, l.SourceID, l.TargetID); err != nil {
			return err
		}
		p.Done++
		if (i+1)%originalsBatch == 0 {
			if err := r.checkpoint(ctx); err != nil {
				return err
			}
		}
	}
	return nil
}

// contact takes in, as a customer, a contact no document named.
func (r *run) contact(ctx context.Context, raw json.RawMessage) (string, error) {
	var c mbimport.Contact
	if err := json.Unmarshal(raw, &c); err != nil {
		return "", errNotReadable
	}
	for _, kind := range []string{linkCustomer, linkSupplier} {
		if _, ok, err := r.target(ctx, kind, c.ID); err != nil || ok {
			return "", err
		}
	}
	// Held as a supplier: the owner's decision takes it in.
	if rv, err := r.held(ctx, linkSupplier, c.ID); err != nil || rv != nil {
		return "", err
	}
	_, err := r.partyOf(ctx, c.ID, mbimport.PartyOf(c), linkCustomer)
	return "", err
}

func (r *run) financialAccount(ctx context.Context, raw json.RawMessage) (string, error) {
	var a mbimport.FinancialAccount
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", errNotReadable
	}
	if a.Type != "FinancialAccount::BankAccount" && a.Type != "BankAccount" {
		// Cash, payment provider and credit card accounts: their
		// transactions come in as a bank account's would not, so they
		// are left out.
		return "", nil
	}
	name := mbimport.Text(a.Name)
	if name == "" {
		name = mbimport.Text(a.Identifier)
	}
	return r.s.d.Targets.FinancialAccount(ctx, FinancialAccount{Name: name, IBAN: strings.ReplaceAll(mbimport.Text(a.Identifier), " ", ""),
		Currency: currency(a.Currency)})
}

// mutation takes a bank transaction in, matched with what Moneybird
// matched it with (matchAgain).
func (r *run) mutation(ctx context.Context, raw json.RawMessage) (string, error) {
	var m mbimport.FinancialMutation
	if err := json.Unmarshal(raw, &m); err != nil {
		return "", errNotReadable
	}
	account, ok, err := r.target(ctx, linkFinancial, m.FinancialAccountID)
	if err != nil || !ok {
		// Not a bank account here.
		return "", err
	}
	tx, err := r.adoptOrRecord(ctx, account, m)
	if err != nil {
		return "", err
	}
	// Linked at once: a run that stops while matching it goes on with
	// the transaction it made.
	if err := r.link(ctx, linkMutation, m.ID, tx); err != nil {
		return "", err
	}
	return tx, r.matchMutation(ctx, tx, m)
}

// matchAgain matches a bank transaction an earlier importer took in
// unmatched.
func (r *run) matchAgain(ctx context.Context, raw json.RawMessage, tx string) error {
	var m mbimport.FinancialMutation
	if err := json.Unmarshal(raw, &m); err != nil {
		return errNotReadable
	}
	return r.matchMutation(ctx, tx, m)
}

// vatPaid is the account Moneybird books a VAT return's payment on (VAT
// paid, RGS BSchBepBtwAfo), "" when the chart has none.
func (r *run) vatPaid() string {
	for _, a := range r.chart {
		if strings.EqualFold(a.Taxonomy, "BSchBepBtwAfo") {
			return a.ID
		}
	}
	return ""
}

// matchMutation matches a bank transaction as Moneybird did: each document
// it paid (the payment recorded with the document when there is one, so
// it is not paid twice), a VAT return's payment on VAT paid, and each part
// booked on a ledger account; what is left waits on the suspense account.
// A transaction matched already (by hand, or by a run before) is left as
// it is. A part that cannot be matched is a problem; the rest still is.
func (r *run) matchMutation(ctx context.Context, tx string, m mbimport.FinancialMutation) error {
	if len(m.Payments) == 0 && len(m.Bookings) == 0 {
		return nil
	}
	matched, err := r.s.d.Targets.TransactionMatched(ctx, tx)
	if err != nil || matched {
		return err
	}
	sign := int64(1)
	if amount, _ := mbimport.Minor(m.Amount); amount < 0 {
		sign = -1
	}
	for _, p := range m.Payments {
		if err := r.matchPayment(ctx, tx, sign, p); err != nil {
			if !recordError(err) {
				return err
			}
			if err := r.problem(ctx, mbimport.StepFinancialMutations, m.ID, "a payment it made was not matched: "+err.Error()); err != nil {
				return err
			}
		}
	}
	for _, b := range m.Bookings {
		acc, err := r.account(ctx, &b.LedgerAccountID, func(ledger.Account) bool { return true })
		if err != nil {
			return err
		}
		amount, err := mbimport.Minor(b.Price)
		if err == nil && acc == nil {
			err = errNoBookingAccount
		}
		if err == nil {
			err = r.s.d.Targets.MatchPart(ctx, tx, TransactionPart{LedgerAccountID: *acc, AmountMinor: amount})
		}
		if err != nil {
			if !recordError(err) {
				return err
			}
			if err := r.problem(ctx, mbimport.StepFinancialMutations, m.ID, "a part booked on a category was not matched: "+err.Error()); err != nil {
				return err
			}
		}
	}
	return nil
}

// matchPayment matches the part of transaction tx (sign: its direction)
// that paid one document.
func (r *run) matchPayment(ctx context.Context, tx string, sign int64, p mbimport.Payment) error {
	pay, err := payment(p)
	if err != nil {
		return err
	}
	if p.InvoiceType == "VatDocument" {
		acc := r.vatPaid()
		if acc == "" {
			return errNoVATPaidAccount
		}
		return r.s.d.Targets.MatchPart(ctx, tx, TransactionPart{LedgerAccountID: acc, AmountMinor: sign * abs(pay.AmountMinor)})
	}
	kind, doc, err := r.paidDocument(ctx, p)
	if err != nil {
		return err
	}
	if doc == "" {
		return errPaidDocumentMissing
	}
	ok, err := r.s.d.Targets.MatchRecorded(ctx, tx, kind, doc, pay)
	if err != nil || ok {
		return err
	}
	// Not recorded with its document (it did not come in): it is now.
	return r.s.d.Targets.MatchPart(ctx, tx, TransactionPart{Kind: kind, DocumentID: doc, AmountMinor: abs(pay.AmountMinor)})
}

// paidDocument is the document here a Moneybird payment paid: a sales
// invoice, a sale invoiced elsewhere or a purchase; "" when it did not
// come in.
func (r *run) paidDocument(ctx context.Context, p mbimport.Payment) (DocumentKind, string, error) {
	tries := []struct {
		link string
		kind DocumentKind
	}{{linkPurchase, IncomingDocument}, {linkExternalSale, SalesDocument}, {linkSalesInvoice, SalesDocument}}
	if p.InvoiceType == "SalesInvoice" {
		tries = tries[2:]
	}
	for _, t := range tries {
		id, ok, err := r.target(ctx, t.link, p.InvoiceID)
		if err != nil || ok {
			return t.kind, id, err
		}
	}
	return "", "", nil
}

func abs(n int64) int64 {
	if n < 0 {
		return -n
	}
	return n
}

// transactionOf is a Moneybird bank transaction as the shop keeps it.
func transactionOf(m mbimport.FinancialMutation) (Transaction, error) {
	date, err := mbimport.Date(m.Date)
	if err != nil {
		return Transaction{}, err
	}
	amount, err := mbimport.Minor(m.Amount)
	if err != nil {
		return Transaction{}, err
	}
	return Transaction{Date: date, AmountMinor: amount,
		CounterpartyName: mbimport.Text(m.ContraAccountName), CounterpartyIBAN: strings.ReplaceAll(mbimport.Text(m.ContraAccountNumber), " ", ""),
		Description: mbimport.Text(m.Message)}, nil
}

// assetOf is the asset as the shop takes it in: Moneybird's accounts --
// the asset's, the accumulated depreciation under it and its group's
// depreciation cost, when all came in -- and its first month written off
// as Moneybird did.
func (r *run) assetOf(ctx context.Context, a mbimport.Asset) (Asset, error) {
	account, ok, err := r.target(ctx, linkLedgerAccount, mbimport.Ref(a.LedgerAccountID))
	if err != nil {
		return Asset{}, err
	}
	if !ok {
		return Asset{}, errNoAssetLedger
	}
	if a.Plan == nil || !a.Plan.Active {
		return Asset{}, errNoPlan
	}
	date, err := mbimport.Date(a.PurchaseDate)
	if err != nil {
		return Asset{}, err
	}
	cost, err := mbimport.Minor(a.PurchaseValue)
	if err != nil {
		return Asset{}, err
	}
	residual, err := mbimport.Minor(a.Plan.ResidualValue)
	if err != nil {
		return Asset{}, err
	}
	// Years as Moneybird writes them ("5.0"), in months.
	months, err := mbimport.Milli(a.Plan.LifespanInYears)
	if err != nil {
		return Asset{}, err
	}
	out := Asset{Name: a.Name, AssetAccountID: account, PurchaseDate: date, CostMinor: cost, ResidualMinor: residual,
		LifeMonths: int(months * 12 / 1000), ProrateFirstMonth: a.ProratesFirstMonth()}
	if out.DepreciationAccountID, out.ExpenseAccountID, err = r.writeOffAccounts(ctx, mbimport.Ref(a.LedgerAccountID)); err != nil {
		return Asset{}, err
	}
	return out, nil
}

// writeOffAccounts are the shop's accounts for Moneybird's accumulated
// depreciation and depreciation cost of an asset account; both "" unless
// both came in, so the shop's fixed asset roles take over.
func (r *run) writeOffAccounts(ctx context.Context, assetAccount mbimport.ID) (string, string, error) {
	if r.ledger == nil {
		raws, err := r.reader.List(ctx, r.admin(), "ledger_accounts")
		if err != nil {
			return "", "", err
		}
		r.ledger = []mbimport.LedgerAccount{}
		for _, raw := range raws {
			var l mbimport.LedgerAccount
			if json.Unmarshal(raw, &l) == nil {
				r.ledger = append(r.ledger, l)
			}
		}
	}
	dep, exp := mbimport.AssetAccounts(r.ledger, assetAccount)
	depID, okDep, err := r.target(ctx, linkLedgerAccount, dep)
	if err != nil {
		return "", "", err
	}
	expID, okExp, err := r.target(ctx, linkLedgerAccount, exp)
	if err != nil || !okDep || !okExp {
		return "", "", err
	}
	return depID, expID, nil
}

// assetAgain puts right an asset an earlier importer took in: Moneybird's
// accounts and first month.
func (r *run) assetAgain(ctx context.Context, raw json.RawMessage, id string) error {
	var a mbimport.Asset
	if err := json.Unmarshal(raw, &a); err != nil {
		return errNotReadable
	}
	in, err := r.assetOf(ctx, a)
	if err != nil {
		return err
	}
	return r.s.d.Targets.UpdateAsset(ctx, id, in)
}

func (r *run) asset(ctx context.Context, raw json.RawMessage) (string, error) {
	var a mbimport.Asset
	if err := json.Unmarshal(raw, &a); err != nil {
		return "", errNotReadable
	}
	in, err := r.assetOf(ctx, a)
	if err != nil {
		return "", err
	}
	id, err := r.s.d.Targets.CreateAsset(ctx, in)
	if err != nil {
		return "", err
	}
	if a.Disposed() {
		if err := r.problem(ctx, mbimport.StepAssets, a.ID, "the asset is sold or scrapped in Moneybird; record its disposal by hand"); err != nil {
			return "", err
		}
	}
	return id, nil
}

// hasPayment says whether any payment has an amount.
func hasPayment(ps []mbimport.Payment) bool {
	for _, p := range ps {
		if !p.Price.IsZero() {
			return true
		}
	}
	return false
}

// appendNew adds the files not there yet: a mail Moneybird kept carries
// the invoice it also has on its own.
func appendNew(have, files []File) []File {
	for _, f := range files {
		if !slices.ContainsFunc(have, func(h File) bool { return bytes.Equal(h.Data, f.Data) }) {
			have = append(have, f)
		}
	}
	return have
}
