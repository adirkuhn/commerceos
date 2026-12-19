//go:build integration

package repositories_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	bankingapp "github.com/adirkuhn/commerceos/application/banking"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	journalapp "github.com/adirkuhn/commerceos/application/journal"
	"github.com/adirkuhn/commerceos/application/orderrules"
	postingapp "github.com/adirkuhn/commerceos/application/posting"
	"github.com/adirkuhn/commerceos/domain/banking"
	integrationsDomain "github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/domain/ledger"
	"github.com/adirkuhn/commerceos/domain/mbimport"
	omsDomain "github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/paymentmethods"
	"github.com/adirkuhn/commerceos/domain/workflows"
	incominghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/incoming"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// The cross-source matrix, sales invoices and their payments: a sale the
// bookkeeping import brings (as a sales invoice or as a sale invoiced
// elsewhere), that an order rule invoices from the shop's order, and whose
// payment the import, the rule (settling a paid order) or bank matching
// records. Each pair in both orders and each source twice give one
// invoice and one payment, each source's link on it, and a journal that
// counts the sale and the money once; sales that only look alike stay
// apart.

// saleRecord is one real-world sale: the shop's order and how the books
// recorded it.
type saleRecord struct {
	order     string // the order's number
	number    string // the invoice number in the books
	reference string // the books' reference (names the order, or "")
	day       time.Time
	paid      bool // the books recorded its payment, the till took it
}

// invoiceMatrixEnv is a shop with the books in a bookkeeping import, a
// rule invoicing paid till sales, and a bank account.
type invoiceMatrixEnv struct {
	t          *testing.T
	shop       importTestShop
	sales      []saleRecord
	applier    *orderrules.Applier
	bank       *bankingapp.Service
	post       *postingapp.Service
	warehouse  string
	vatID      string
	accountID  string
	orders     map[string]string // number -> id
	bankTxs    map[string]string // order number -> bank transaction
	roles      map[ledger.Role]string
	settle     bool
	revolutAcc string
}

const saleTotal = 3025 // 2 x 12.50 at 21%

func newInvoiceMatrixEnv(t *testing.T, settle bool, external bool, sales ...saleRecord) *invoiceMatrixEnv {
	var records []string
	for i, s := range sales {
		payments := "[]"
		if s.paid {
			payments = fmt.Sprintf(`[{"id": %d, "payment_date": %q, "price": "30.25"}]`, 900+i, s.day.Format(time.DateOnly))
		}
		details := `[{"ledger_account_id": 1, "tax_rate_id": 21, "amount_decimal": "2.0", "description": "Coffee beans", "price": "12.5"}]`
		if external {
			// A sale invoiced elsewhere: its reference is its number there.
			records = append(records, fmt.Sprintf(`{"id": %d, "contact_id": 30, "reference": %q, "date": %q, "state": "open", "currency": "EUR",
				"total_price_incl_tax": "30.25", "details": %s, "payments": %s}`, 700+i, s.number, s.day.Format(time.DateOnly), details, payments))
			continue
		}
		records = append(records, fmt.Sprintf(`{"id": %d, "contact_id": 30, "invoice_id": %q, "reference": %q, "state": "open", "invoice_date": %q,
			"due_date": %q, "currency": "EUR", "total_price_incl_tax": "30.25", "details": %s, "payments": %s}`,
			700+i, s.number, s.reference, s.day.Format(time.DateOnly), s.day.AddDate(0, 0, 14).Format(time.DateOnly), details, payments))
	}
	o := standInBooksOptions{Synced: map[string][]string{
		"sales_invoices": {}, "external_sales_invoices": {}, "documents/purchase_invoices": {}, "documents/receipts": {},
		"financial_mutations": {}, "contacts": {},
	}}
	if external {
		o.Synced["external_sales_invoices"] = records
	} else {
		o.Synced["sales_invoices"] = records
	}
	srv := standInBooks(t, o)
	t.Cleanup(srv.Close)
	now := sales[0].day.AddDate(0, 0, 3)
	shop := newImportShop(t, srv, now)
	db := shop.db
	e := &invoiceMatrixEnv{t: t, shop: shop, sales: sales, orders: map[string]string{}, bankTxs: map[string]string{}, settle: settle,
		roles: map[ledger.Role]string{}}

	_, e.warehouse = seedProductSKUWarehouse(t, db, shop.ctx)
	e.vatID = shop.value(`SELECT id::text FROM vat_codes WHERE key = 'sales_high'`)
	rules := repositories.NewOrderRuleRepo(db)
	bankRepo := repositories.NewBankingRepo(db)
	require.NoError(t, tenant.WithTenant(shop.ctx, db, func(ctx context.Context) error {
		var accounts []ledger.Account
		require.NoError(t, tx(ctx).Raw(`SELECT id, role FROM ledger_accounts WHERE role IS NOT NULL AND role <> ''`).Scan(&accounts).Error)
		for _, a := range accounts {
			e.roles[a.Role] = a.ID
		}
		wf, err := workflows.New(shop.tid, workflows.Input{Name: "Till", PaymentTermDays: 0}, now)
		require.NoError(t, err)
		require.NoError(t, repositories.NewWorkflowRepo(db).Create(ctx, wf))
		rule, err := workflows.NewOrderRule(shop.tid, wf.ID, workflows.RuleInput{Name: "Till sales", Enabled: true, Sources: []string{"pos"},
			PaymentMethods: []string{"Revolut"}, TriggerStatus: "completed", Action: "issue", Settle: settle}, sales[0].day.AddDate(0, 0, -7))
		require.NoError(t, err)
		require.NoError(t, rules.CreateRule(ctx, rule))
		revolut := bankAccount(t, ctx, bankRepo, shop.tid, banking.AccountInput{Name: "Card payments", Kind: banking.KindPaymentProvider,
			Provider: banking.ProviderRevolut, Currency: "EUR", Active: true})
		require.NoError(t, tx(ctx).Exec(`UPDATE financial_accounts SET ledger_account_id = ? WHERE id = ?`, e.roles[ledger.RoleBank], revolut.ID).Error)
		e.revolutAcc = revolut.ID
		settings, err := workflows.NewRuleSettings("Walk-in")
		require.NoError(t, err)
		require.NoError(t, rules.SaveRuleSettings(ctx, settings))
		return repositories.NewPaymentMethodRepo(db).Save(ctx, []paymentmethods.Method{{Channel: "pos", Code: "revolut", AccountID: &revolut.ID}})
	}))
	svc := invoicehandler.NewService(db, shop.outbox)
	e.applier = orderrules.NewApplier(orderrules.Deps{DB: db, Rules: rules, Settings: rules, Orders: repositories.NewSalesOrderRepo(db),
		Origins: appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db)), Activities: repositories.NewSalesOrderActivityRepo(db),
		Invoices: svc, Notifier: quietNotifier{}, Outbox: shop.outbox, Now: func() time.Time { return now }})
	e.bank = bankingapp.NewService(db, bankRepo, shop.outbox).WithClock(func() time.Time { return now }).
		WithShop(repositories.NewTenantSettingsRepo(db)).
		WithMatching(bankRepo, repositories.NewInvoiceRepo(db), svc, repositories.NewIncomingDocumentRepo(db), incominghandler.PaymentService(db, shop.outbox)).WithSources(bankRepo)
	a, err := e.bank.CreateAccount(tenant.WithRole(shop.ctx, tenant.RoleCustomerAdmin), banking.AccountInput{Name: "Business",
		Kind: banking.KindBank, IBAN: matrixIBAN, Currency: "EUR", Active: true})
	require.NoError(t, err)
	e.accountID = a.ID
	journal := repositories.NewJournalRepo(db)
	ledgerRepo := repositories.NewLedgerRepo(db)
	e.post = postingapp.NewService(postingapp.Deps{
		DB: db, Poster: journalapp.NewPoster(journal, ledgerRepo, repositories.NewPeriodsRepo(db), shop.outbox), Entries: journal,
		Index: repositories.NewPostingRepo(db), Chart: ledgerRepo, Setups: repositories.NewLedgerSetupRepo(db),
		Settings: repositories.NewTenantSettingsRepo(db), Invoices: repositories.NewInvoiceRepo(db),
		Documents: repositories.NewIncomingDocumentRepo(db), Bank: bankRepo, Matches: bankRepo, Outbox: shop.outbox,
	})
	return e
}

// importBooks runs the bookkeeping import.
func (e *invoiceMatrixEnv) importBooks() {
	_, err := e.shop.svc.Start(e.shop.ctx, "good-token", "100")
	require.NoError(e.t, err)
	require.NoError(e.t, e.shop.svc.RunDue(context.Background()))
	st, err := e.shop.svc.Status(e.shop.ctx)
	require.NoError(e.t, err)
	require.Equal(e.t, mbimport.Done, st.Job.State, st.Job.LastError)
}

// order is the shop's paid till sale for s, made when first asked.
func (e *invoiceMatrixEnv) order(s saleRecord) string {
	if id, ok := e.orders[s.order]; ok {
		return id
	}
	t := e.t
	require.NoError(t, tenant.WithTenant(e.shop.ctx, e.shop.db, func(ctx context.Context) error {
		day := s.day
		o := omsDomain.SalesOrder{TenantID: e.shop.tid, Number: s.order, WarehouseID: e.warehouse, CurrencyCode: "EUR",
			Status: omsDomain.SalesOrderStatusCompleted, PaymentMethod: "Revolut", TaxTotalMinorUnits: 525, TotalMinorUnits: saleTotal,
			DatePaid: &day, OccurredAt: day, CreatedAt: day, UpdatedAt: day}
		require.NoError(t, repositories.NewSalesOrderRepo(e.shop.db).Create(ctx, &o))
		li := omsDomain.SalesOrderLineItem{TenantID: e.shop.tid, SalesOrderID: o.ID, Name: "Coffee beans", Quantity: 2, PriceMinorUnits: 1250,
			TotalMinorUnits: 2500, TotalTaxMinorUnits: 525, VATCodeID: &e.vatID, CreatedAt: day}
		require.NoError(t, repositories.NewSalesOrderLineItemRepo(e.shop.db).Create(ctx, &li))
		e.orders[s.order] = o.ID
		return repositories.NewSalesOrderOriginRepo(e.shop.db).Save(ctx, &integrationsDomain.SalesOrderOrigin{TenantID: e.shop.tid,
			SalesOrderID: o.ID, Origin: integrationsDomain.OriginPOS, ExternalOrderID: "till-" + s.order, CreatedAt: day})
	}))
	return e.orders[s.order]
}

// applyRules lets the order rule invoice each sale's order.
func (e *invoiceMatrixEnv) applyRules() {
	for _, s := range e.sales {
		require.NoError(e.t, e.applier.Apply(e.shop.ctx, e.order(s)))
	}
}

// invoiceOf is the invoice that has the sale: by the order, else by the
// books' number.
func (e *invoiceMatrixEnv) invoiceOf(s saleRecord) string {
	if id, ok := e.orders[s.order]; ok {
		if inv := e.shop.value(`SELECT COALESCE(MAX(id::text), '') FROM invoices WHERE sales_order_id = ?`, id); inv != "" {
			return inv
		}
	}
	return e.shop.value(`SELECT COALESCE(MAX(id::text), '') FROM invoices WHERE number = ?`, s.number)
}

// matchBank brings each sale's money in on the bank and matches it with
// its invoice once there is one (a transaction that came first is matched
// when its invoice comes in).
func (e *invoiceMatrixEnv) matchBank() {
	admin := tenant.WithRole(e.shop.ctx, tenant.RoleCustomerAdmin)
	for _, s := range e.sales {
		txID, ok := e.bankTxs[s.order]
		if !ok {
			tx, err := e.bank.CreateTransaction(admin, e.accountID, banking.TransactionInput{BookingDate: s.day, AmountMinor: saleTotal,
				CounterpartyName: "Example Shop B.V.", Description: "Payment " + s.order})
			require.NoError(e.t, err)
			txID = tx.ID
			e.bankTxs[s.order] = txID
		}
		inv := e.invoiceOf(s)
		if inv == "" {
			continue
		}
		m, err := e.bank.GetMatches(admin, txID)
		require.NoError(e.t, err)
		if len(m.Payments) > 0 || len(m.Allocations) > 0 {
			continue
		}
		_, err = e.bank.Link(admin, txID, bankingapp.LinkInput{InvoiceID: inv, AmountMinor: saleTotal})
		require.NoError(e.t, err)
	}
}

func (e *invoiceMatrixEnv) deliver(source string) {
	switch source {
	case "bookkeeping import":
		e.importBooks()
	case "order rule":
		e.applyRules()
	case "bank matching":
		e.matchBank()
	default:
		e.t.Fatalf("no source %q", source)
	}
}

// linked says the source's link to the invoice is kept.
func (e *invoiceMatrixEnv) linked(source string, s saleRecord, invoiceID string) bool {
	switch source {
	case "bookkeeping import":
		return e.shop.count(`SELECT count(*) FROM moneybird_import_links WHERE kind IN ('sales_invoice', 'external_sales_invoice') AND target_id = ?`, invoiceID) > 0
	case "order rule":
		return e.shop.count(`SELECT count(*) FROM invoices WHERE id = ? AND sales_order_id = ?`, invoiceID, e.orders[s.order]) > 0
	}
	return false
}

// paymentKeyed says the payment carries the source's link.
func (e *invoiceMatrixEnv) paymentKeyed(source, paymentID string, s saleRecord) bool {
	switch source {
	case "bookkeeping import":
		return e.shop.count(`SELECT count(*) FROM external_refs WHERE entity = 'invoice_payment' AND entity_id = ? AND source = 'bookkeeping_import'`, paymentID) > 0
	case "order rule":
		return e.shop.count(`SELECT count(*) FROM external_refs WHERE entity = 'invoice_payment' AND entity_id = ? AND source = 'order'`, paymentID) > 0
	case "bank matching":
		return e.shop.count(`SELECT count(*) FROM invoice_payments WHERE id = ? AND bank_transaction_id = ?`, paymentID, e.bankTxs[s.order]) > 0
	}
	return false
}

// journal posts what is due and gives the debtors' and revenue balances.
func (e *invoiceMatrixEnv) journal() (debtors, revenue int64) {
	_, err := e.post.SyncAll(e.shop.ctx, false)
	require.NoError(e.t, err)
	require.NoError(e.t, tenant.WithTenant(e.shop.ctx, e.shop.db, func(ctx context.Context) error {
		return tx(ctx).Raw(`SELECT COALESCE(SUM(jl.amount_minor), 0) FROM journal_lines jl JOIN ledger_accounts la ON la.id = jl.ledger_account_id
			WHERE la.type = 'revenue'`).Scan(&revenue).Error
	}))
	return ledgerBalance(e.t, e.shop.ctx, e.shop.db, e.roles[ledger.RoleDebtors]), revenue
}

var saleDay0 = time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)

func TestDedupeMatrix_SalesInvoices(t *testing.T) {
	t.Parallel()
	type variant struct {
		name     string
		external bool
		sale     saleRecord
	}
	variants := []variant{
		{"sales invoice naming the order", false, saleRecord{order: "CO-2001", number: "2026-0001", reference: "Order #CO-2001", day: saleDay0}},
		{"sales invoice numbered as the order", false, saleRecord{order: "CO-2001", number: "CO-2001", day: saleDay0}},
		{"sale invoiced elsewhere", true, saleRecord{order: "CO-2001", number: "CO-2001", day: saleDay0}},
	}
	sources := []string{"bookkeeping import", "order rule"}
	for _, v := range variants {
		for _, a := range sources {
			for _, b := range sources {
				t.Run(v.name+": "+a+" then "+b, func(t *testing.T) {
					t.Parallel()
					e := newInvoiceMatrixEnv(t, false, v.external, v.sale)
					e.deliver(a)
					e.deliver(b)
					require.Equal(t, 1, e.shop.count(`SELECT count(*) FROM invoices`), "one invoice for the one sale")
					inv := e.invoiceOf(v.sale)
					require.NotEmpty(t, inv)
					if a == "order rule" || b == "order rule" {
						e.order(v.sale) // the order exists whenever the rule ran
					}
					for _, s := range []string{a, b} {
						assert.True(t, e.linked(s, v.sale, inv), "%s's link is on the invoice", s)
					}
					debtors, revenue := e.journal()
					assert.Equal(t, int64(saleTotal), debtors, "the sale is owed once")
					assert.Equal(t, int64(-2500), revenue, "revenue counted once")
				})
			}
		}
	}
	// Two sales of one customer, of one total, in one week, with their
	// own numbers: both stay, whichever source brings them.
	alike := []saleRecord{
		{order: "CO-3001", number: "2026-0011", reference: "Order #CO-3001", day: saleDay0},
		{order: "CO-3002", number: "2026-0012", reference: "Order #CO-3002", day: saleDay0.AddDate(0, 0, 2)},
	}
	for _, a := range sources {
		for _, b := range sources {
			t.Run("two alike sales: "+a+" then "+b, func(t *testing.T) {
				t.Parallel()
				e := newInvoiceMatrixEnv(t, false, false, alike...)
				e.deliver(a)
				e.deliver(b)
				assert.Equal(t, 2, e.shop.count(`SELECT count(*) FROM invoices`), "two sales stay two invoices")
				debtors, revenue := e.journal()
				assert.Equal(t, int64(2*saleTotal), debtors)
				assert.Equal(t, int64(-5000), revenue)
			})
		}
	}
}

func TestDedupeMatrix_InvoicePayments(t *testing.T) {
	t.Parallel()
	sale := saleRecord{order: "CO-2001", number: "2026-0001", reference: "Order #CO-2001", day: saleDay0, paid: true}
	sources := []string{"bookkeeping import", "order rule", "bank matching"}
	for _, a := range sources {
		for _, b := range sources {
			t.Run(a+" then "+b, func(t *testing.T) {
				t.Parallel()
				if (a == "order rule" && b == "bank matching") || (a == "bank matching" && b == "order rule") {
					t.Skip("an order rule settles a till sale paid by card on the card provider's account; " +
						"that money never reaches the bank as this sale's own transaction, so the two never meet")
				}
				e := newInvoiceMatrixEnv(t, a != "bank matching" || b != "bank matching", false, sale)
				if a == "bank matching" && b == "bank matching" {
					e.applyRules() // the invoice, not settled: the bank brings its money
				}
				e.deliver(a)
				e.deliver(b)
				if a == "bank matching" {
					e.deliver(a) // matched once the invoice is there
				}
				require.Equal(t, 1, e.shop.count(`SELECT count(*) FROM invoices`))
				inv := e.invoiceOf(sale)
				require.Equal(t, 1, e.shop.count(`SELECT count(*) FROM invoice_payments WHERE invoice_id = ?`, inv), "one payment")
				pay := e.shop.value(`SELECT id::text FROM invoice_payments WHERE invoice_id = ?`, inv)
				first := a
				if a == "bank matching" {
					first = b // the transaction waited for its invoice
				}
				if first != "order rule" || b == "order rule" {
					assert.True(t, e.paymentKeyed(first, pay, sale), "%s's link is on the payment", first)
				}
				if b == "bank matching" || a == "bank matching" {
					assert.True(t, e.paymentKeyed("bank matching", pay, sale), "the bank transaction is on the payment")
				}
				debtors, _ := e.journal()
				assert.Equal(t, int64(0), debtors, "paid once: nothing owed, nothing overpaid")
			})
		}
	}
	// Two genuine part payments of one amount, each with its own bank
	// transaction: both stay.
	t.Run("two equal part payments each with its own transaction", func(t *testing.T) {
		t.Parallel()
		e := newInvoiceMatrixEnv(t, false, false, saleRecord{order: "CO-4001", number: "2026-0021", reference: "Order #CO-4001", day: saleDay0})
		e.importBooks()
		inv := e.invoiceOf(e.sales[0])
		admin := tenant.WithRole(e.shop.ctx, tenant.RoleCustomerAdmin)
		for i := 0; i < 2; i++ {
			tx, err := e.bank.CreateTransaction(admin, e.accountID, banking.TransactionInput{BookingDate: saleDay0.AddDate(0, 0, i), AmountMinor: 1500,
				CounterpartyName: "Example Shop B.V.", Description: fmt.Sprintf("part %d", i+1)})
			require.NoError(t, err)
			_, err = e.bank.Link(admin, tx.ID, bankingapp.LinkInput{InvoiceID: inv, AmountMinor: 1500})
			require.NoError(t, err)
		}
		assert.Equal(t, 2, e.shop.count(`SELECT count(*) FROM invoice_payments WHERE invoice_id = ?`, inv), "two part payments stay two")
		debtors, _ := e.journal()
		assert.Equal(t, int64(saleTotal-3000), debtors)
	})
}
