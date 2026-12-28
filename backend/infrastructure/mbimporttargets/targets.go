// Package mbimporttargets takes a Moneybird import's records in through
// the shop's own use cases (application/mbimport.Targets): customers,
// suppliers, external invoices, incoming documents, bank transactions and
// fixed assets are checked, stored, raised as events and posted exactly
// as when made by hand.
package mbimporttargets

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"

	appassets "github.com/adirkuhn/commerceos/application/assets"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appfx "github.com/adirkuhn/commerceos/application/fx"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	appjournal "github.com/adirkuhn/commerceos/application/journal"
	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	appsuppliers "github.com/adirkuhn/commerceos/application/suppliers"
	"github.com/adirkuhn/commerceos/domain/assets"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/dedupe"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/events"
	"github.com/adirkuhn/commerceos/domain/fx"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/journal"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/paydedupe"
	"github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/emailin"
	fxhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/fx"
	incominghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/incoming"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	journalhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/journal"
	statementshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/statements"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/patch"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// Targets implements application/mbimport.Targets.
type Targets struct {
	db          *gorm.DB
	chart       *repositories.LedgerRepo
	setups      *repositories.LedgerSetupRepo
	vat         *repositories.VATCodeRepo
	settings    *repositories.TenantSettingsRepo
	customers   *appcustomers.CreateCustomerUseCase
	suppliers   *appsuppliers.CreateSupplierUseCase
	getCustomer *appcustomers.GetCustomerUseCase
	setCustomer *appcustomers.UpdateCustomerUseCase
	getSupplier *appsuppliers.GetSupplierUseCase
	setSupplier *appsuppliers.UpdateSupplierUseCase
	invoices    *appinvoices.Service
	incoming    *appincoming.Service
	banking     *appbanking.Service
	// matcher matches transactions; banking does not, so a transaction
	// taken in is never matched by the shop's own rules on its way in.
	matcher *appbanking.Service
	assets  *appassets.Service
	journal *appjournal.Service
	rates   *appfx.Service
	outbox  eventrecord.Enqueuer
}

var _ appmb.Targets = (*Targets)(nil)

// New wires the shop's use cases; files keeps originals and attachments.
func New(db *gorm.DB, outbox eventrecord.Enqueuer, files pms.FileStorage) *Targets {
	settings := repositories.NewTenantSettingsRepo(db)
	bankRepo := repositories.NewBankingRepo(db)
	customerRepo, supplierRepo := repositories.NewCustomerRepo(db), repositories.NewSupplierRepo(db)
	incomingRepo := repositories.NewIncomingDocumentRepo(db)
	return &Targets{
		db: db, chart: repositories.NewLedgerRepo(db), setups: repositories.NewLedgerSetupRepo(db),
		vat: repositories.NewVATCodeRepo(db), settings: settings,
		customers:   appcustomers.NewCreateCustomerUseCase(db, customerRepo, outbox),
		suppliers:   appsuppliers.NewCreateSupplierUseCase(db, supplierRepo, outbox),
		getCustomer: appcustomers.NewGetCustomerUseCase(db, customerRepo),
		setCustomer: appcustomers.NewUpdateCustomerUseCase(db, customerRepo, repositories.NewCustomerShippingAddressRepo(db), outbox),
		getSupplier: appsuppliers.NewGetSupplierUseCase(db, supplierRepo),
		setSupplier: appsuppliers.NewUpdateSupplierUseCase(db, supplierRepo, outbox),
		invoices:    invoicehandler.NewService(db, outbox).WithFiles(files),
		// No reading: the records come with their lines.
		incoming: appincoming.NewService(db, incomingRepo, repositories.NewVATCodeRepo(db), settings, files, outbox).
			WithRates(repositories.NewExchangeRateRepo(db)).
			WithDedupe(appincoming.Dedupe{Store: incomingRepo, Refs: repositories.NewPartyRepo(db), Merger: incomingRepo,
				Bookings: incomingRepo, Locks: repositories.NewPeriodsRepo(db)}).
			WithPaymentRefs(repositories.NewPaymentDedupeRepo(db)),
		banking: appbanking.NewService(db, bankRepo, outbox).WithShop(settings).WithSources(bankRepo),
		matcher: appbanking.NewService(db, bankRepo, outbox).WithShop(settings).
			WithMatching(bankRepo, repositories.NewInvoiceRepo(db), invoicehandler.NewService(db, outbox),
				repositories.NewIncomingDocumentRepo(db), incominghandler.PaymentService(db, outbox)),
		assets:  statementshandler.NewAssetService(db, outbox),
		journal: journalhandler.NewService(db, outbox),
		rates:   fxhandler.NewService(db, outbox),
		outbox:  outbox,
	}
}

func (t *Targets) in(ctx context.Context, f func(ctx context.Context) error) error {
	return tenant.WithTenant(ctx, t.db, f)
}

func (t *Targets) Chart(ctx context.Context) ([]ledger.Account, bool, error) {
	var list []ledger.Account
	var set bool
	err := t.in(ctx, func(ctx context.Context) error {
		s, err := t.setups.Get(ctx)
		if err != nil {
			return err
		}
		set = s != nil
		list, err = t.chart.List(ctx)
		return err
	})
	return list, set, err
}

// AddAccount adds a category the chart lacks.
func (t *Targets) AddAccount(ctx context.Context, a ledger.Account) (string, error) {
	err := t.in(ctx, func(ctx context.Context) error {
		a.TenantID = tenant.IDFromContext(ctx)
		list := []ledger.Account{a}
		if err := t.chart.CreateAll(ctx, list); err != nil {
			return err
		}
		all, err := t.chart.List(ctx)
		if err != nil {
			return err
		}
		for _, x := range all {
			if x.Code == a.Code {
				a.ID = x.ID
			}
		}
		if a.Type == ledger.Revenue && a.Taxonomy != "" {
			return t.linkRevenue(ctx)
		}
		return nil
	})
	return a.ID, err
}

// linkRevenue gives the sales codes without a revenue account the
// chart's RGS turnover account of their box, as a chart set up by hand.
func (t *Targets) linkRevenue(ctx context.Context) error {
	return appbookkeeping.NewRevenueLinker(t.chart, t.vat).Link(ctx)
}

// SetUpChart starts the chart of a shop that has none with an account per
// role (ledger.ImportPlan), raised as a chart set up by hand is.
func (t *Targets) SetUpChart(ctx context.Context) (bool, error) {
	created := false
	err := t.in(ctx, func(ctx context.Context) error {
		existing, err := t.setups.Get(ctx)
		if err != nil || existing != nil {
			return err
		}
		language := "en"
		if s, err := t.settings.Get(ctx); err != nil {
			return err
		} else if s != nil && s.Language != "" {
			language = string(s.Language)
		}
		plan := ledger.ImportPlan(language)
		tenantID := tenant.IDFromContext(ctx)
		for i := range plan {
			plan[i].TenantID = tenantID
		}
		if err := t.chart.CreateAll(ctx, plan); err != nil {
			return err
		}
		// Not held: the import brings the books in on purpose, with the
		// uses its own chart had, so posting starts right away.
		if err := t.setups.Save(ctx, ledger.Setup{TenantID: tenantID, SetUpAt: time.Now().UTC()}); err != nil {
			return err
		}
		if err := t.linkRevenue(ctx); err != nil {
			return err
		}
		created = true
		return eventrecord.Record(ctx, t.outbox, events.ChartSetUp, tenantID,
			eventrecord.Data{"scheme": "", "sections": []string{}, "accounts": len(plan)})
	})
	return created, err
}

func (t *Targets) VATCodes(ctx context.Context) ([]vat.Code, string, error) {
	var codes []vat.Code
	home := ""
	err := t.in(ctx, func(ctx context.Context) error {
		var err error
		if codes, err = t.vat.List(ctx); err != nil {
			return err
		}
		s, err := t.settings.Get(ctx)
		if err != nil {
			return err
		}
		if s != nil {
			home = s.DefaultTaxCountry
		}
		return nil
	})
	return codes, home, err
}

// AddVATCode adds a code a Moneybird rate needs, after the shop's others,
// raised as any added code is.
func (t *Targets) AddVATCode(ctx context.Context, c vat.Code) (string, error) {
	err := t.in(ctx, func(ctx context.Context) error {
		existing, err := t.vat.List(ctx)
		if err != nil {
			return err
		}
		c.TenantID, c.Position, c.IsDefault, c.Key = tenant.IDFromContext(ctx), 0, false, ""
		for _, x := range existing {
			if x.Position >= c.Position {
				c.Position = x.Position + 1
			}
		}
		if err := c.Validate(); err != nil {
			return err
		}
		created := []vat.Code{c}
		if err := t.vat.CreateAll(ctx, created); err != nil {
			return err
		}
		c = created[0]
		if err := t.linkRevenue(ctx); err != nil {
			return err
		}
		return eventrecord.Record(ctx, t.outbox, events.VATCodeCreated, c.ID, eventrecord.Data{"rate_basis_points": c.RateBasisPoints})
	})
	return c.ID, err
}

type knownRow struct {
	ID         string
	Name       string
	Email      string
	Phone      string
	VATNumber  string
	KVKNumber  string
	IBAN       string
	PostalCode string
	City       string
}

func (t *Targets) known(ctx context.Context, query string) ([]mbimport.Known, error) {
	var rows []knownRow
	err := t.in(ctx, func(ctx context.Context) error {
		tx, _ := txctx.FromContext(ctx)
		return tx.WithContext(ctx).Raw(query).Scan(&rows).Error
	})
	out := make([]mbimport.Known, len(rows))
	for i, r := range rows {
		out[i] = mbimport.Known(r)
	}
	return out, err
}

func (t *Targets) Customers(ctx context.Context) ([]mbimport.Known, error) {
	return t.known(ctx, `SELECT id, COALESCE(NULLIF(company_name, ''), billing_company, '') AS name,
		COALESCE(NULLIF(email, ''), billing_email, '') AS email,
		COALESCE(NULLIF(phone_e164, ''), NULLIF(billing_phone, ''), shipping_phone, '') AS phone,
		COALESCE(vat_number, '') AS vat_number, COALESCE(kvk_number, '') AS kvk_number, COALESCE(iban, '') AS iban,
		COALESCE(billing_postcode, '') AS postal_code, COALESCE(billing_city, '') AS city FROM customers`)
}

func (t *Targets) Suppliers(ctx context.Context) ([]mbimport.Known, error) {
	return t.known(ctx, `SELECT id, name, COALESCE(email, '') AS email, COALESCE(phone, '') AS phone,
		COALESCE(vat_number, '') AS vat_number, COALESCE(kvk_number, '') AS kvk_number, COALESCE(iban, '') AS iban,
		COALESCE(postcode, '') AS postal_code, COALESCE(city, '') AS city FROM suppliers`)
}

func (t *Targets) CreateCustomer(ctx context.Context, p mbimport.Party) (string, error) {
	in := appcustomers.CreateCustomerInput{Type: customers.TypePrivate, CompanyName: p.CompanyName, ClientNumber: p.ClientNumber,
		KVKNumber: p.KVKNumber, VATNumber: p.VATNumber, Email: p.Email, FirstName: p.FirstName, LastName: p.LastName,
		Billing: customers.Address{FirstName: p.FirstName, LastName: p.LastName, Company: p.CompanyName, Address1: p.Street,
			Address2: p.Street2, City: p.City, Postcode: p.PostalCode, Country: p.Country, Email: p.Email, Phone: p.Phone},
		ShipToBilling: true, CreatedAt: p.CreatedAt}
	if p.IsCompany() {
		in.Type = customers.TypeCompany
	}
	if in.FirstName == "" && in.LastName == "" && !p.IsCompany() {
		in.LastName = p.Name()
	}
	c, err := t.customers.Execute(ctx, in)
	if err != nil {
		// A client number already taken here gets a new one.
		in.ClientNumber = ""
		if c, err = t.customers.Execute(ctx, in); err != nil {
			return "", err
		}
	}
	return c.ID, nil
}

func (t *Targets) CreateSupplier(ctx context.Context, p mbimport.Party) (string, error) {
	s, err := t.suppliers.Execute(ctx, appsuppliers.CreateSupplierInput{Name: p.Name(), Email: p.Email, Phone: p.Phone,
		Country: p.Country, Status: suppliers.SupplierStatusActive, CreatedAt: p.CreatedAt,
		Details: suppliers.Details{Address1: p.Street, Address2: p.Street2, Postcode: p.PostalCode, City: p.City,
			VATNumber: p.VATNumber, KVKNumber: p.KVKNumber}})
	if err != nil {
		return "", err
	}
	return s.ID, nil
}

// MergeCustomer fills the customer's empty fields from the contact and
// saves the whole record through the customer update; nothing is saved
// when there is nothing new.
func (t *Targets) MergeCustomer(ctx context.Context, id string, p mbimport.Party) error {
	c, err := t.getCustomer.Execute(ctx, id)
	if err != nil {
		return err
	}
	m, changed := fillCustomer(*c, p)
	if !changed {
		return nil
	}
	inv := m.Invoicing
	_, err = t.setCustomer.Execute(ctx, appcustomers.UpdateCustomerInput{ID: id, Type: &m.Type, CompanyName: &m.CompanyName,
		ClientNumber: &m.ClientNumber, KVKNumber: &m.KVKNumber, VATNumber: &m.VATNumber, Email: patch.Of(m.Email),
		FirstName: patch.Of(m.FirstName), LastName: patch.Of(m.LastName), Username: patch.Of(m.Username), Role: patch.Of(m.Role),
		Billing: patch.Of(m.Billing), ShipToBilling: &m.ShipToBilling, AvatarURL: patch.Of(m.AvatarURL),
		CustomerNote: patch.Of(m.CustomerNote), Invoicing: &inv})
	return err
}

// MergeSupplier fills the supplier's empty fields from the contact and
// saves the whole record through the supplier update.
func (t *Targets) MergeSupplier(ctx context.Context, id string, p mbimport.Party) error {
	s, err := t.getSupplier.Execute(ctx, id)
	if err != nil {
		return err
	}
	m, changed := fillSupplier(*s, p)
	if !changed {
		return nil
	}
	_, err = t.setSupplier.Execute(ctx, appsuppliers.UpdateSupplierInput{ID: id, Name: patch.Of(m.Name), Email: patch.Of(m.Email),
		Phone: patch.Of(m.Phone), Country: patch.Of(m.Country), LeadTimeDays: patch.Of(m.LeadTimeDays),
		PaymentTermDays: patch.Of(m.PaymentTermDays), DefaultLedgerAccountID: patch.Of(m.DefaultLedgerAccountID),
		Status: patch.Of(m.Status), Notes: patch.Of(m.Notes), Details: patch.Of(m.Details)})
	return err
}

// invoiceLines are a sales invoice's lines as typed, each keeping the
// amounts Moneybird charged on it.
func invoiceLines(lines []appmb.Line) []appinvoices.LineInput {
	out := make([]appinvoices.LineInput, len(lines))
	for i, l := range lines {
		out[i] = appinvoices.LineInput{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
			VATCodeID: l.VATCodeID, LedgerAccountID: l.LedgerAccountID}
		if l.NetMinor != nil && l.VATMinor != nil {
			// What Moneybird charged: its unit price, to 6 decimals, then
			// shows with its decimals (invoices.Line.UnitPriceE4).
			out[i] = out[i].WithCharged(*l.NetMinor, *l.VATMinor)
		}
	}
	return out
}

func (t *Targets) RecordSalesInvoice(ctx context.Context, in appmb.SalesInvoice) (string, error) {
	var file *appinvoices.Upload
	if in.Original != nil {
		file = &appinvoices.Upload{Name: in.Original.Name, Data: in.Original.Data}
	}
	inv, err := t.invoices.RecordExternal(ctx, appinvoices.ExternalInput{
		Draft: appinvoices.DraftInput{CustomerID: in.CustomerID, Reference: in.Reference, Currency: in.Currency,
			PricesIncludeTax: in.PricesIncludeTax, Lines: invoiceLines(in.Lines)},
		Number: in.Number, Date: in.Date, DueDate: in.DueDate, FXRateMicros: in.FXRateMicros, SalesOrderID: in.SalesOrderID}, file)
	if err != nil {
		return "", err
	}
	return inv.ID, nil
}

// ExistingSales are the invoices already stored, from any source, that the
// sales of a batch are (see appmb.Targets).
func (t *Targets) ExistingSales(ctx context.Context, admin string, in []appmb.SaleCandidate) (map[mbimport.ID]appmb.ExistingSale, error) {
	cands := make([]invoices.Candidate, len(in))
	for i, c := range in {
		cands[i] = invoices.Candidate{Number: c.Number, Currency: c.Currency, Source: invoices.SourceBookkeepingImport,
			ConnectionID: admin, ExternalID: string(c.SourceID)}
		if c.TotalMinor != nil {
			cands[i].Gross, cands[i].HasTotal = *c.TotalMinor, true
		}
	}
	matches, err := t.invoices.FindExisting(ctx, cands)
	if err != nil {
		return nil, err
	}
	out := make(map[mbimport.ID]appmb.ExistingSale, len(matches))
	for _, m := range matches {
		inv, err := t.invoices.Get(ctx, m.ID)
		if err != nil {
			return nil, err
		}
		out[in[m.Index].SourceID] = appmb.ExistingSale{InvoiceID: m.ID, Paid: len(inv.Payments) > 0}
	}
	return out, nil
}

// LinkSale records that a sales invoice of the import came in as the
// invoice already stored.
func (t *Targets) LinkSale(ctx context.Context, invoiceID string) error {
	return t.invoices.LinkSource(ctx, invoiceID, invoices.SourceBookkeepingImport)
}

// OrdersByKeys finds the shop's orders by number or by their id where they
// came from, with the invoice each has.
func (t *Targets) OrdersByKeys(ctx context.Context, keys []string) (map[string]appmb.OrderMatch, error) {
	found, err := t.invoices.OrdersByKeys(ctx, keys)
	if err != nil {
		return nil, err
	}
	out := make(map[string]appmb.OrderMatch, len(found))
	for k, m := range found {
		om := appmb.OrderMatch{OrderID: m.OrderID, InvoiceID: m.InvoiceID, Several: m.Several}
		if m.InvoiceID != "" {
			// Only an invoiced order is read: an invoice numbered as the
			// order is the same sale only with the same total.
			inv, err := t.invoices.Get(ctx, m.InvoiceID)
			if err != nil {
				return nil, err
			}
			om.InvoiceCurrency, om.InvoiceGrossMinor = inv.Currency, inv.Totals().Gross
		}
		out[k] = om
	}
	return out, nil
}

// AttachInvoiceOriginal adds an invoice's PDF from Moneybird, named after
// its number.
func (t *Targets) AttachInvoiceOriginal(ctx context.Context, invoiceID string, pdf []byte) error {
	inv, err := t.invoices.Get(ctx, invoiceID)
	if err != nil {
		return err
	}
	name := "original.pdf"
	if inv.Number != "" {
		name = inv.Number + ".pdf"
	}
	_, err = t.invoices.AttachExternalOriginal(ctx, invoiceID, appinvoices.Upload{Name: name, Data: pdf})
	return err
}

func (t *Targets) RecordInvoicePayment(ctx context.Context, id string, p appmb.Payment) error {
	_, err := t.invoices.RecordPayment(ctx, id, appinvoices.PaymentInput{PaidOn: p.Date, AmountMinor: p.AmountMinor, Note: "Moneybird",
		LedgerAccountID: p.LedgerAccountID, Source: paymentSource(p)})
	return err
}

// Unpack is what of a Moneybird attachment the shop keeps: a file that
// passes an upload's check as it is; a mail Moneybird kept with the
// document (.eml) as the documents in it, none when it has none. Any other
// file is refused, with its kind.
func (t *Targets) Unpack(name, contentType string, data []byte) ([]appmb.File, string, error) {
	if isMail(name, contentType) {
		m, err := emailin.Parse(data)
		if err != nil {
			return nil, mailType, err
		}
		out := make([]appmb.File, 0, len(m.Files))
		for _, f := range m.Files {
			if appincoming.Usable(f.Data) {
				out = append(out, appmb.File{Name: f.Name, Data: f.Data})
			}
		}
		return out, mailType, nil
	}
	kind := appincoming.Sniff(data)
	if err := incoming.CheckFile(kind, int64(len(data))); err != nil {
		return nil, kind, err
	}
	return []appmb.File{{Name: name, Data: data}}, kind, nil
}

const mailType = "message/rfc822"

func isMail(name, contentType string) bool {
	return strings.EqualFold(filepath.Ext(name), ".eml") || strings.EqualFold(strings.TrimSpace(strings.Split(contentType, ";")[0]), mailType)
}

func purchaseKind(in appmb.Purchase) incoming.Kind {
	if in.Kind == "receipt" {
		return incoming.Receipt
	}
	return incoming.PurchaseInvoice
}

// ExistingPurchase is the document already stored, from any source, that
// the purchase is (see appmb.Targets).
func (t *Targets) ExistingPurchase(ctx context.Context, admin string, sourceID mbimport.ID, in appmb.Purchase) (string, error) {
	date := in.Date
	c := incoming.Candidate{Kind: purchaseKind(in), SupplierID: in.SupplierID, Reference: in.Reference, DocumentDate: &date,
		Currency: in.Currency, Source: incoming.SourceBookkeepingImport, ConnectionID: admin, ExternalID: string(sourceID)}
	if in.TotalMinor != nil {
		c.Owed, c.HasTotal = c.Kind.Sign()**in.TotalMinor, true
	}
	for _, f := range in.Files {
		sum := sha256.Sum256(f.Data)
		c.Files = append(c.Files, hex.EncodeToString(sum[:]))
	}
	id, _, err := t.incoming.FindExisting(ctx, c)
	return id, err
}

// LinkPurchase takes the purchase in onto the document already stored
// (see appmb.Targets): a draft fills its empty fields from it, its lines
// when it has none, and is booked unless the purchase was not; a booked
// one stays as it is.
func (t *Targets) LinkPurchase(ctx context.Context, documentID string, in appmb.Purchase) (appmb.LinkedPurchase, error) {
	d, err := t.incoming.Get(ctx, documentID)
	if err != nil {
		return appmb.LinkedPurchase{}, err
	}
	if err := t.incoming.LinkSource(ctx, documentID, incoming.SourceBookkeepingImport); err != nil {
		return appmb.LinkedPurchase{}, err
	}
	out := appmb.LinkedPurchase{Booked: d.Status == incoming.Booked, Payments: len(d.Payments) > 0}
	if d.Status != incoming.Draft {
		return out, nil
	}
	if _, err := t.incoming.Update(ctx, documentID, filledFrom(*d, in)); err != nil {
		return out, err
	}
	if len(d.Lines) == 0 && in.FXRateMicros != nil && d.FXRateMicros == nil {
		if _, err := t.incoming.SetExchangeRate(ctx, documentID, in.FXRateMicros); err != nil {
			return out, err
		}
	}
	if in.Unbooked {
		return out, nil
	}
	if _, err := t.incoming.Book(ctx, documentID); err != nil {
		// Left a draft, filled in, for the shop to book: a required field
		// the import has no value for, say.
		if errors.As(err, new(*errs.Coded)) {
			return out, nil
		}
		return out, err
	}
	out.Booked = true
	return out, nil
}

// purchaseLine is a Moneybird purchase line as entered here, at its exact
// unit price.
func purchaseLine(l appmb.Line) appincoming.LineInput {
	exact := l.UnitPriceE4
	return appincoming.LineInput{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
		UnitPriceE4: &exact, VATCodeID: l.VATCodeID, LedgerAccountID: l.LedgerAccountID}
}

// filledFrom is a draft's content with its empty fields filled from the
// purchase: its own fields and lines stay.
func filledFrom(d incoming.Document, in appmb.Purchase) appincoming.UpdateInput {
	out := appincoming.UpdateInput{SupplierID: d.SupplierID, Reference: d.Reference, CorrectsReference: d.CorrectsReference,
		DocumentDate: d.DocumentDate, DueDate: d.DueDate, Currency: d.Currency, PricesIncludeTax: d.PricesIncludeTax, Notes: d.Notes}
	if out.SupplierID == nil {
		out.SupplierID = in.SupplierID
	}
	if out.Reference == "" {
		out.Reference = in.Reference
	}
	if out.DocumentDate == nil {
		date := in.Date
		out.DocumentDate = &date
	}
	if out.DueDate == nil && in.DueDate != nil && !in.DueDate.Before(*out.DocumentDate) {
		due := *in.DueDate
		out.DueDate = &due
	}
	for _, l := range d.Lines {
		exact := l.UnitPriceE4()
		out.Lines = append(out.Lines, appincoming.LineInput{Description: l.Description, QuantityMilli: l.QuantityMilli,
			UnitPriceMinor: l.UnitPriceMinor, UnitPriceE4: &exact, VATCodeID: l.VATCodeID, LedgerAccountID: l.LedgerAccountID})
	}
	if len(d.Lines) == 0 {
		out.Kind = purchaseKind(in)
		out.Currency, out.PricesIncludeTax = in.Currency, in.PricesIncludeTax
		for _, l := range in.Lines {
			out.Lines = append(out.Lines, purchaseLine(l))
		}
	}
	return out
}

// RecordPurchase adds the document with its files, fills it in and books it.
func (t *Targets) RecordPurchase(ctx context.Context, in appmb.Purchase) (string, error) {
	var uploads []appincoming.Upload
	for _, f := range in.Files {
		uploads = append(uploads, appincoming.Upload{Name: f.Name, Data: f.Data})
	}
	d, err := t.incoming.Create(ctx, purchaseKind(in), in.Currency, uploads)
	if err != nil {
		return "", err
	}
	lines := make([]appincoming.LineInput, len(in.Lines))
	for i, l := range in.Lines {
		lines[i] = purchaseLine(l)
	}
	date := in.Date
	due := in.DueDate
	if due == nil {
		due = &date
	}
	if _, err := t.incoming.Update(ctx, d.ID, appincoming.UpdateInput{SupplierID: in.SupplierID, Reference: in.Reference,
		DocumentDate: &date, DueDate: due, Currency: in.Currency, PricesIncludeTax: in.PricesIncludeTax, Lines: lines}); err != nil {
		_ = t.incoming.Delete(ctx, d.ID)
		return "", err
	}
	if in.FXRateMicros != nil {
		if _, err := t.incoming.SetExchangeRate(ctx, d.ID, in.FXRateMicros); err != nil {
			_ = t.incoming.Delete(ctx, d.ID)
			return "", err
		}
	}
	if in.Unbooked {
		return d.ID, nil
	}
	if _, err := t.incoming.Book(ctx, d.ID); err != nil {
		_ = t.incoming.Delete(ctx, d.ID)
		return "", err
	}
	return d.ID, nil
}

// ShopCurrency is the shop's own currency (EUR when none is set).
func (t *Targets) ShopCurrency(ctx context.Context) (string, error) {
	var out string
	err := t.in(ctx, func(ctx context.Context) error {
		s, err := t.settings.Get(ctx)
		if err != nil {
			return err
		}
		if s != nil {
			out = s.DefaultCurrency
		}
		return nil
	})
	if out == "" {
		out = "EUR"
	}
	return out, err
}

// KeepRate keeps a rate Moneybird booked a payment at as the day's manual
// rate, unless the day has a rate already (typed in, from ECB, or kept
// for an earlier payment).
func (t *Targets) KeepRate(ctx context.Context, currency string, date time.Time, rateMicros int64) error {
	have, err := t.rates.RateOn(ctx, currency, date)
	if errors.Is(err, fx.ErrExchangeRateNotFound) {
		have, err = nil, nil
	}
	if err != nil {
		return err
	}
	if have != nil && have.RateDate.Equal(fx.Day(date)) {
		return nil
	}
	_, err = t.rates.SetManual(ctx, currency, date, rateMicros)
	return err
}

func (t *Targets) RecordPurchasePayment(ctx context.Context, id string, p appmb.Payment) error {
	_, err := t.incoming.RecordPayment(ctx, id, appincoming.PaymentInput{PaidOn: p.Date, AmountMinor: p.AmountMinor, Note: "Moneybird",
		LedgerAccountID: p.LedgerAccountID, Source: paymentSource(p)})
	return err
}

// paymentSource is the import as the source of a payment: recorded once,
// and linked to the same payment the document has from another source
// (application/paydedupe).
func paymentSource(p appmb.Payment) *dedupe.Ref {
	return &dedupe.Ref{Source: paydedupe.SourceBookkeepingImport, ConnectionID: p.Administration, ExternalID: p.SourceID}
}

// BookPurchasePaymentOn books the document's payment of p's day and amount
// that waits for its bank transaction on p's account.
func (t *Targets) BookPurchasePaymentOn(ctx context.Context, documentID string, p appmb.Payment) (bool, error) {
	if p.LedgerAccountID == nil {
		return false, nil
	}
	d, err := t.incoming.Get(ctx, documentID)
	if err != nil {
		return false, err
	}
	waiting, ok := d.WaitingPayment(p.Date, p.AmountMinor)
	if !ok {
		return false, nil
	}
	return true, t.incoming.BookPaymentOn(ctx, documentID, waiting.ID, *p.LedgerAccountID)
}

// FillPurchaseCategories gives the document's lines without a category the
// one accounts has for their position.
func (t *Targets) FillPurchaseCategories(ctx context.Context, documentID string, accounts map[int]string) (int, error) {
	return t.incoming.FillCategories(ctx, documentID, accounts)
}

// FinancialAccount finds the bank account with the IBAN, else adds it.
func (t *Targets) FinancialAccount(ctx context.Context, in appmb.FinancialAccount) (string, error) {
	list, err := t.banking.ListAccounts(ctx)
	if err != nil {
		return "", err
	}
	for _, a := range list {
		if in.IBAN != "" && strings.EqualFold(strings.ReplaceAll(a.IBAN, " ", ""), in.IBAN) {
			return a.ID, nil
		}
	}
	a, err := t.banking.CreateAccount(ctx, banking.AccountInput{Name: in.Name, Kind: banking.KindBank,
		IBAN: in.IBAN, Currency: in.Currency, Active: true})
	if err != nil {
		return "", err
	}
	return a.ID, nil
}

func (t *Targets) RecordTransaction(ctx context.Context, accountID string, in appmb.Transaction) (string, error) {
	tx, err := t.banking.CreateTransaction(ctx, accountID, banking.TransactionInput{BookingDate: in.Date, AmountMinor: in.AmountMinor,
		CounterpartyName: in.CounterpartyName, CounterpartyIBAN: in.CounterpartyIBAN, Description: in.Description})
	if err != nil {
		return "", err
	}
	return tx.ID, nil
}

// ExistingTransactions are the rows on the accounts already, from a bank
// connection or a statement file, that transactions of a batch are (see
// appmb.Targets): the batch is matched an account at a time.
func (t *Targets) ExistingTransactions(ctx context.Context, in []appmb.TransactionCandidate) (map[mbimport.ID]string, error) {
	var order []string
	byAccount := map[string][]int{}
	for i, c := range in {
		if _, ok := byAccount[c.AccountID]; !ok {
			order = append(order, c.AccountID)
		}
		byAccount[c.AccountID] = append(byAccount[c.AccountID], i)
	}
	out := map[mbimport.ID]string{}
	for _, account := range order {
		idx := byAccount[account]
		rows := make([]banking.Transaction, len(idx))
		for j, i := range idx {
			c := in[i]
			rows[j] = banking.Transaction{AccountID: account, Source: banking.SourceManual, BookingDate: c.Date, AmountMinor: c.AmountMinor,
				CounterpartyName: c.CounterpartyName, CounterpartyIBAN: c.CounterpartyIBAN, Description: c.Description}
		}
		matches, err := t.banking.FindExisting(ctx, rows)
		if err != nil {
			return nil, err
		}
		for _, m := range matches {
			out[in[idx[m.Index]].SourceID] = m.ID
		}
	}
	return out, nil
}

// AdoptTransaction records that a transaction of the import came in as the
// row already on the account.
func (t *Targets) AdoptTransaction(ctx context.Context, transactionID string) error {
	return t.banking.Adopt(ctx, transactionID)
}

// TransactionMatched says the transaction is matched with anything.
func (t *Targets) TransactionMatched(ctx context.Context, transactionID string) (bool, error) {
	m, err := t.matcher.GetMatches(ctx, transactionID)
	if err != nil {
		return false, err
	}
	return len(m.Payments) > 0 || len(m.Allocations) > 0, nil
}

func target(kind appmb.DocumentKind) banking.Target {
	if kind == appmb.SalesDocument {
		return banking.TargetInvoice
	}
	return banking.TargetIncoming
}

// MatchRecorded matches the transaction with the document's payment that
// waits for it.
func (t *Targets) MatchRecorded(ctx context.Context, transactionID string, kind appmb.DocumentKind, documentID string, p appmb.Payment) (bool, error) {
	return t.matcher.MatchRecorded(ctx, transactionID, target(kind), documentID, p.Date, p.AmountMinor)
}

// MatchPart matches part of the transaction with a document or a category.
func (t *Targets) MatchPart(ctx context.Context, transactionID string, part appmb.TransactionPart) error {
	in := appbanking.LinkInput{AmountMinor: part.AmountMinor, Note: "Moneybird"}
	switch {
	case part.DocumentID != "" && part.Kind == appmb.SalesDocument:
		in.InvoiceID = part.DocumentID
	case part.DocumentID != "":
		in.IncomingID = part.DocumentID
	default:
		acc := part.LedgerAccountID
		in.LedgerAccountID = &acc
	}
	_, err := t.matcher.Link(ctx, transactionID, in)
	return err
}

// CreateAsset adds an asset. A chart without fixed asset accounts (one
// made from Moneybird has none) gets them first, as Settings would set
// them up: the asset's own account holds the cost when it has no other
// use, the rest are found by their RGS code or added.
func (t *Targets) CreateAsset(ctx context.Context, in appmb.Asset) (string, error) {
	prorate := in.ProrateFirstMonth
	input := appassets.Input{Name: in.Name, AssetAccountID: in.AssetAccountID, DepreciationAccountID: in.DepreciationAccountID,
		ExpenseAccountID: in.ExpenseAccountID, PurchaseDate: in.PurchaseDate, Cost: in.CostMinor, Residual: in.ResidualMinor,
		LifeMonths: in.LifeMonths, ProrateFirstMonth: &prorate}
	a, err := t.assets.Create(ctx, input)
	if errors.Is(err, assets.ErrAccountsMissing) {
		if err = t.setUpAssetAccounts(ctx, in.AssetAccountID); err == nil {
			a, err = t.assets.Create(ctx, input)
		}
	}
	if err != nil {
		return "", err
	}
	return a.ID, nil
}

// PostJournalEntry books the entry as one typed in by hand: checked
// against the chart and the period lock, raised as an event, and
// reversible like any other.
func (t *Targets) PostJournalEntry(ctx context.Context, in appmb.JournalEntry) (string, error) {
	lines := make([]journal.Line, len(in.Lines))
	for i, l := range in.Lines {
		lines[i] = journal.Line{AccountID: l.AccountID, AmountMinor: l.AmountMinor, Description: l.Description,
			CustomerID: l.CustomerID, SupplierID: l.SupplierID}
	}
	e, err := t.journal.CreateManual(ctx, in.Date, in.Description, lines)
	if err != nil {
		return "", err
	}
	return e.ID, nil
}

// UpdateAsset gives an asset taken in before the accounts in names (those
// it does not name stay) and how its first month is written off; what
// else the shop changed on it stays.
func (t *Targets) UpdateAsset(ctx context.Context, id string, in appmb.Asset) error {
	d, err := t.assets.Get(ctx, id)
	if err != nil {
		return err
	}
	a := d.Asset
	pick := func(given, have string) string {
		if given != "" {
			return given
		}
		return have
	}
	start, prorate := a.StartMonth, in.ProrateFirstMonth
	_, err = t.assets.Update(ctx, id, appassets.Input{Name: a.Name, Description: a.Description,
		AssetAccountID:        pick(in.AssetAccountID, a.AssetAccountID),
		DepreciationAccountID: pick(in.DepreciationAccountID, a.DepreciationAccountID),
		ExpenseAccountID:      pick(in.ExpenseAccountID, a.ExpenseAccountID),
		PurchaseDate:          a.PurchaseDate, Cost: a.Cost, Residual: a.Residual, LifeMonths: a.LifeMonths, StartMonth: &start,
		From: a.From, ProrateFirstMonth: &prorate})
	return err
}

func (t *Targets) setUpAssetAccounts(ctx context.Context, costAccountID string) error {
	var picks map[ledger.Role]string
	if costAccountID != "" {
		picks = map[ledger.Role]string{ledger.RoleFixedAssets: costAccountID}
	}
	_, err := t.assets.SetUpAccounts(ctx, picks)
	if errors.Is(err, ledger.ErrAssetAccountTaken) {
		_, err = t.assets.SetUpAccounts(ctx, nil)
	}
	return err
}
