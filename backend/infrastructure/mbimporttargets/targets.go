// Package mbimporttargets takes a Moneybird import's records in through
// the shop's own use cases (application/mbimport.Targets): customers,
// suppliers, external invoices, incoming documents, bank transactions and
// fixed assets are checked, stored, raised as events and posted exactly
// as when made by hand.
package mbimporttargets

import (
	"context"
	"strings"

	"gorm.io/gorm"

	appassets "github.com/adirkuhn/commerceos/application/assets"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appincoming "github.com/adirkuhn/commerceos/application/incoming"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	appsuppliers "github.com/adirkuhn/commerceos/application/suppliers"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	"github.com/adirkuhn/commerceos/domain/pms"
	"github.com/adirkuhn/commerceos/domain/suppliers"
	"github.com/adirkuhn/commerceos/domain/vat"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	statementshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/statements"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
	"github.com/adirkuhn/commerceos/internal/txctx"
)

// Targets implements application/mbimport.Targets.
type Targets struct {
	db        *gorm.DB
	chart     *repositories.LedgerRepo
	setups    *repositories.LedgerSetupRepo
	vat       *repositories.VATCodeRepo
	settings  *repositories.TenantSettingsRepo
	customers *appcustomers.CreateCustomerUseCase
	suppliers *appsuppliers.CreateSupplierUseCase
	invoices  *appinvoices.Service
	incoming  *appincoming.Service
	banking   *appbanking.Service
	assets    *appassets.Service
}

var _ appmb.Targets = (*Targets)(nil)

// New wires the shop's use cases; files keeps originals and attachments.
func New(db *gorm.DB, outbox eventrecord.Enqueuer, files pms.FileStorage) *Targets {
	settings := repositories.NewTenantSettingsRepo(db)
	bankRepo := repositories.NewBankingRepo(db)
	return &Targets{
		db: db, chart: repositories.NewLedgerRepo(db), setups: repositories.NewLedgerSetupRepo(db),
		vat: repositories.NewVATCodeRepo(db), settings: settings,
		customers: appcustomers.NewCreateCustomerUseCase(db, repositories.NewCustomerRepo(db), outbox),
		suppliers: appsuppliers.NewCreateSupplierUseCase(db, repositories.NewSupplierRepo(db), outbox),
		invoices:  invoicehandler.NewService(db, outbox).WithFiles(files),
		// No reading: the records come with their lines.
		incoming: appincoming.NewService(db, repositories.NewIncomingDocumentRepo(db), repositories.NewVATCodeRepo(db), settings, files, outbox).
			WithRates(repositories.NewExchangeRateRepo(db)),
		banking: appbanking.NewService(db, bankRepo, outbox).WithShop(settings),
		assets:  statementshandler.NewAssetService(db, outbox),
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
		return nil
	})
	return a.ID, err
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

type knownRow struct {
	ID        string
	Name      string
	Email     string
	VATNumber string
	KVKNumber string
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
	return t.known(ctx, `SELECT id, company_name AS name, email, vat_number, kvk_number FROM customers`)
}

func (t *Targets) Suppliers(ctx context.Context) ([]mbimport.Known, error) {
	return t.known(ctx, `SELECT id, name, email, vat_number, kvk_number FROM suppliers`)
}

func (t *Targets) CreateCustomer(ctx context.Context, p mbimport.Party) (string, error) {
	in := appcustomers.CreateCustomerInput{Type: customers.TypePrivate, CompanyName: p.CompanyName, ClientNumber: p.ClientNumber,
		KVKNumber: p.KVKNumber, VATNumber: p.VATNumber, Email: p.Email, FirstName: p.FirstName, LastName: p.LastName,
		Billing: customers.Address{FirstName: p.FirstName, LastName: p.LastName, Company: p.CompanyName, Address1: p.Street,
			Address2: p.Street2, City: p.City, Postcode: p.PostalCode, Country: p.Country, Email: p.Email, Phone: p.Phone},
		ShipToBilling: true}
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
		Country: p.Country, Status: suppliers.SupplierStatusActive,
		Details: suppliers.Details{Address1: p.Street, Address2: p.Street2, Postcode: p.PostalCode, City: p.City,
			VATNumber: p.VATNumber, KVKNumber: p.KVKNumber}})
	if err != nil {
		return "", err
	}
	return s.ID, nil
}

func invoiceLines(lines []appmb.Line) []appinvoices.LineInput {
	out := make([]appinvoices.LineInput, len(lines))
	for i, l := range lines {
		out[i] = appinvoices.LineInput{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
			VATCodeID: l.VATCodeID, LedgerAccountID: l.LedgerAccountID}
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
		Number: in.Number, Date: in.Date, DueDate: in.DueDate}, file)
	if err != nil {
		return "", err
	}
	return inv.ID, nil
}

func (t *Targets) RecordInvoicePayment(ctx context.Context, id string, p appmb.Payment) error {
	_, err := t.invoices.RecordPayment(ctx, id, appinvoices.PaymentInput{PaidOn: p.Date, AmountMinor: p.AmountMinor, Note: "Moneybird"})
	return err
}

// RecordPurchase adds the document with its files, fills it in and books it.
func (t *Targets) RecordPurchase(ctx context.Context, in appmb.Purchase) (string, error) {
	var uploads []appincoming.Upload
	for _, f := range in.Files {
		uploads = append(uploads, appincoming.Upload{Name: f.Name, Data: f.Data})
	}
	kind := incoming.PurchaseInvoice
	if in.Kind == "receipt" {
		kind = incoming.Receipt
	}
	d, err := t.incoming.Create(ctx, kind, in.Currency, uploads)
	if err != nil {
		return "", err
	}
	lines := make([]appincoming.LineInput, len(in.Lines))
	for i, l := range in.Lines {
		lines[i] = appincoming.LineInput{Description: l.Description, QuantityMilli: l.QuantityMilli, UnitPriceMinor: l.UnitPriceMinor,
			VATCodeID: l.VATCodeID, LedgerAccountID: l.LedgerAccountID}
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
	if _, err := t.incoming.Book(ctx, d.ID); err != nil {
		_ = t.incoming.Delete(ctx, d.ID)
		return "", err
	}
	return d.ID, nil
}

func (t *Targets) RecordPurchasePayment(ctx context.Context, id string, p appmb.Payment) error {
	_, err := t.incoming.RecordPayment(ctx, id, appincoming.PaymentInput{PaidOn: p.Date, AmountMinor: p.AmountMinor, Note: "Moneybird"})
	return err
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

func (t *Targets) CreateAsset(ctx context.Context, in appmb.Asset) (string, error) {
	a, err := t.assets.Create(ctx, appassets.Input{Name: in.Name, AssetAccountID: in.AssetAccountID, PurchaseDate: in.PurchaseDate,
		Cost: in.CostMinor, Residual: in.ResidualMinor, LifeMonths: in.LifeMonths})
	if err != nil {
		return "", err
	}
	return a.ID, nil
}
