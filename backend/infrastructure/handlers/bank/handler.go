// Package bank serves the bank API (api/bank): financial accounts, their
// transactions and statement imports.
package bank

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	openapi_types "github.com/oapi-codegen/runtime/types"
	"gorm.io/gorm"

	genbank "github.com/adirkuhn/commerceos/api/bank"
	appbanking "github.com/adirkuhn/commerceos/application/banking"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	notificationsapp "github.com/adirkuhn/commerceos/application/notifications"
	"github.com/adirkuhn/commerceos/domain/bankfile"
	"github.com/adirkuhn/commerceos/domain/banking"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/domain/incoming"
	"github.com/adirkuhn/commerceos/domain/invoices"
	incominghandler "github.com/adirkuhn/commerceos/infrastructure/handlers/incoming"
	invoicehandler "github.com/adirkuhn/commerceos/infrastructure/handlers/invoices"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type service interface {
	ListAccounts(ctx context.Context) ([]banking.Summary, error)
	GetAccount(ctx context.Context, id string) (*banking.Summary, error)
	CreateAccount(ctx context.Context, in banking.AccountInput) (*banking.Summary, error)
	UpdateAccount(ctx context.Context, id string, in banking.AccountInput) (*banking.Summary, error)
	DeleteAccount(ctx context.Context, id string) error
	ListTransactions(ctx context.Context, f banking.Filter) ([]banking.Transaction, int, error)
	GetTransaction(ctx context.Context, id string) (*banking.Transaction, error)
	CreateTransaction(ctx context.Context, accountID string, in banking.TransactionInput) (*banking.Transaction, error)
	UpdateTransaction(ctx context.Context, id string, in banking.TransactionInput) (*banking.Transaction, error)
	DeleteTransaction(ctx context.Context, id string) error
	Preview(ctx context.Context, data []byte, accountID string) (*appbanking.Preview, error)
	ImportWithMapping(ctx context.Context, file appbanking.Upload, accountID string, mapping *bankfile.CSVMapping) ([]banking.Import, error)
	ListImports(ctx context.Context, accountID string) ([]banking.Import, error)
	UndoImport(ctx context.Context, id string) error
	Mapping(ctx context.Context, accountID string) (*bankfile.CSVMapping, error)
	SaveMapping(ctx context.Context, accountID string, m bankfile.CSVMapping) error
	Duplicates(ctx context.Context, accountID string) ([]banking.DuplicatePair, error)
	Merge(ctx context.Context, keepID, duplicateID string) (*banking.Transaction, error)
	BalanceCheck(ctx context.Context, accountID string) (*banking.BalanceCheck, error)
	UnusableBalanceTypes(ctx context.Context, accountID string) ([]string, error)
}

// maxForm bounds one upload: the file and a little more.
const maxForm = bankfile.MaxSize + 1<<20

type Handler struct {
	svc      service
	match    matchService
	proposal proposalService
	batch    batchService
	conn     connectionService
	payout   payoutService
	// payments is nil when payments recorded twice are not listed.
	payments paymentDedupe
	// syncs reads provider accounts' payout reports; nil: not wired.
	syncs payoutSyncService
}

// NewHandler serves the API; svc also does the matching, the payment
// batches and the live connections.
func NewHandler(svc interface {
	service
	matchService
	proposalService
	batchService
	connectionService
	payoutService
}) *Handler {
	return &Handler{svc: svc, match: svc, proposal: svc, batch: svc, conn: svc, payout: svc}
}

// Register mounts the API on rg. feeds is what the installation can
// connect banks with; each shop switches connections on in its settings.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer, feeds appbanking.Feeds, encryptionSecret string) {
	notifier := notificationsapp.NewDeliverNotificationUseCase(db, repositories.NewNotificationRepo(db),
		repositories.NewNotificationPreferencesRepo(db), outbox)
	svc := NewService(db, outbox, feeds, notifier)
	genbank.RegisterHandlers(rg, NewHandler(svc).WithPaymentDedupe(PaymentDedupe(db, outbox)).
		WithPayoutSyncs(PayoutSyncs(db, outbox, svc, encryptionSecret)))
}

// NewService builds the bank service with everything it does. The API
// and the scheduler's daily sync both build it here, so a sync run by
// the scheduler matches and books exactly as one started by hand.
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer, feeds appbanking.Feeds, notifier appbanking.Notifier) *appbanking.Service {
	repo := repositories.NewBankingRepo(db)
	conns := repositories.NewBankConnectionRepo()
	return appbanking.NewService(db, repo, outbox).
		WithShop(repositories.NewTenantSettingsRepo(db)).
		WithMatching(repo, repositories.NewInvoiceRepo(db), invoicehandler.NewService(db, outbox),
			repositories.NewIncomingDocumentRepo(db), incominghandler.PaymentService(db, outbox)).
		WithProposals(repo).
		WithBatches(repo, repositories.NewCompanyProfileRepo(db)).
		WithFeeds(feeds, conns, conns, notifier).
		WithSources(repo).
		WithBalances(repo).
		WithPayouts(repo).
		WithPayoutBooking(repo, repositories.NewPeriodsRepo(db)).
		WithPaymentSearch(repo)
}

var notFound = []error{banking.ErrNotFound, banking.ErrTransactionNotFound, banking.ErrImportNotFound, banking.ErrBatchNotFound,
	banking.ErrRuleNotFound, banking.ErrLinkNotFound, banking.ErrProposalNotFound, banking.ErrProviderPayoutNotFound, invoices.ErrNotFound, incoming.ErrNotFound}

var conflict = []error{banking.ErrIBANTaken, banking.ErrHasTransactions, banking.ErrHasBookings, banking.ErrNotManual, banking.ErrCurrencyLocked,
	banking.ErrImportInUse, banking.ErrTransactionMatched, banking.ErrRuleNameTaken, banking.ErrBatchPaid,
	banking.ErrPayoutAlreadyBooked, banking.ErrPayoutAmbiguous, banking.ErrPayoutFeePart, banking.ErrBatchRevolutSent, banking.ErrBatchNotRevolut,
	banking.ErrBatchRevolutDraft, banking.ErrProposalStale, banking.ErrMergeBothMatched}

func fail(c *gin.Context, err error) {
	is := func(list []error) bool {
		for _, e := range list {
			if errors.Is(err, e) {
				return true
			}
		}
		return false
	}
	var coded *errs.Coded
	switch {
	case is(notFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case is(conflict):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, banking.ErrBatchRevolutUnsure):
		middleware.FailErr(c, http.StatusBadGateway, "BANK_UNAVAILABLE", err)
	case errors.Is(err, banking.ErrFileTooLarge):
		middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", err)
	case errors.As(err, &coded):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		middleware.FailErr(c, http.StatusInternalServerError, "INTERNAL_ERROR", err)
	}
}

func (h *Handler) ListBankAccounts(c *gin.Context) {
	list, err := h.svc.ListAccounts(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genbank.BankAccount, len(list))
	for i, s := range list {
		out[i] = toAccount(s)
	}
	c.JSON(http.StatusOK, genbank.BankAccountListResponse{Data: out})
}

func (h *Handler) GetBankAccount(c *gin.Context, id string) {
	s, err := h.svc.GetAccount(c.Request.Context(), id)
	h.account(c, http.StatusOK, s, err)
}

func (h *Handler) CreateBankAccount(c *gin.Context) {
	var body genbank.BankAccountInput
	if !bind(c, &body) {
		return
	}
	s, err := h.svc.CreateAccount(c.Request.Context(), accountInput(body))
	h.account(c, http.StatusCreated, s, err)
}

func (h *Handler) UpdateBankAccount(c *gin.Context, id string) {
	var body genbank.BankAccountInput
	if !bind(c, &body) {
		return
	}
	s, err := h.svc.UpdateAccount(c.Request.Context(), id, accountInput(body))
	h.account(c, http.StatusOK, s, err)
}

func (h *Handler) DeleteBankAccount(c *gin.Context, id string) {
	if err := h.svc.DeleteAccount(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) account(c *gin.Context, status int, s *banking.Summary, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(status, genbank.BankAccountResponse{Data: toAccount(*s)})
}

func (h *Handler) ListBankImports(c *gin.Context, id string) {
	list, err := h.svc.ListImports(c.Request.Context(), id)
	h.imports(c, http.StatusOK, list, err)
}

func (h *Handler) imports(c *gin.Context, status int, list []banking.Import, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genbank.BankImport, len(list))
	for i, imp := range list {
		out[i] = genbank.BankImport{Id: imp.ID, AccountId: imp.AccountID, Format: genbank.ImportFormat(imp.Format),
			FileName: imp.FileName, Added: imp.Added, Skipped: imp.Skipped, Adopted: imp.Adopted, CreatedAt: imp.CreatedAt}
	}
	c.JSON(status, genbank.BankImportListResponse{Data: out})
}

func (h *Handler) GetBankCsvMapping(c *gin.Context, id string) {
	m, err := h.svc.Mapping(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genbank.CsvMappingResponse{Data: toMapping(m)})
}

func (h *Handler) PutBankCsvMapping(c *gin.Context, id string) {
	var body genbank.CsvMapping
	if !bind(c, &body) {
		return
	}
	m := fromMapping(body)
	if err := h.svc.SaveMapping(c.Request.Context(), id, m); err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genbank.CsvMappingResponse{Data: toMapping(&m)})
}

func (h *Handler) CreateBankTransaction(c *gin.Context, id string) {
	var body genbank.BankTransactionInput
	if !bind(c, &body) {
		return
	}
	t, err := h.svc.CreateTransaction(c.Request.Context(), id, txInput(body))
	h.transaction(c, http.StatusCreated, t, err)
}

func (h *Handler) ListBankTransactions(c *gin.Context, p genbank.ListBankTransactionsParams) {
	f := banking.Filter{AccountID: deref(p.AccountId), Text: deref(p.Q), Page: 1, PerPage: 50}
	if p.From != nil {
		t := p.From.Time
		f.From = &t
	}
	if p.To != nil {
		t := p.To.Time
		f.To = &t
	}
	if p.Direction != nil {
		f.Direction = string(*p.Direction)
	}
	if p.State != nil {
		f.State = string(*p.State)
	}
	if p.Page != nil {
		f.Page = *p.Page
	}
	if p.PerPage != nil {
		f.PerPage = *p.PerPage
	}
	list, total, err := h.svc.ListTransactions(c.Request.Context(), f)
	if err != nil {
		fail(c, err)
		return
	}
	cur, err := h.currencies(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genbank.BankTransaction, len(list))
	for i, t := range list {
		out[i] = toTransaction(t, cur[t.AccountID])
	}
	var resp genbank.BankTransactionListResponse
	resp.Data = out
	resp.Meta.Total, resp.Meta.Page, resp.Meta.PerPage = total, f.Page, f.PerPage
	c.JSON(http.StatusOK, resp)
}

// currencies maps each account to its currency, which its transactions
// are in.
func (h *Handler) currencies(ctx context.Context) (map[string]string, error) {
	list, err := h.svc.ListAccounts(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(list))
	for _, a := range list {
		out[a.ID] = a.Currency
	}
	return out, nil
}

func (h *Handler) GetBankTransaction(c *gin.Context, id string) {
	t, err := h.svc.GetTransaction(c.Request.Context(), id)
	h.transaction(c, http.StatusOK, t, err)
}

func (h *Handler) UpdateBankTransaction(c *gin.Context, id string) {
	var body genbank.BankTransactionInput
	if !bind(c, &body) {
		return
	}
	t, err := h.svc.UpdateTransaction(c.Request.Context(), id, txInput(body))
	h.transaction(c, http.StatusOK, t, err)
}

func (h *Handler) DeleteBankTransaction(c *gin.Context, id string) {
	if err := h.svc.DeleteTransaction(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) transaction(c *gin.Context, status int, t *banking.Transaction, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	a, err := h.svc.GetAccount(c.Request.Context(), t.AccountID)
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(status, genbank.BankTransactionResponse{Data: toTransaction(*t, a.Currency)})
}

func (h *Handler) ListBankDuplicates(c *gin.Context, id string) {
	ctx := c.Request.Context()
	list, err := h.svc.Duplicates(ctx, id)
	if err != nil {
		fail(c, err)
		return
	}
	a, err := h.svc.GetAccount(ctx, id)
	if err != nil {
		fail(c, err)
		return
	}
	out := make([]genbank.BankDuplicatePair, len(list))
	for i, p := range list {
		out[i] = genbank.BankDuplicatePair{Keep: toTransaction(p.Keep, a.Currency), Drop: toTransaction(p.Drop, a.Currency), Reason: genbank.BankDuplicatePairReason(p.Reason)}
	}
	c.JSON(http.StatusOK, genbank.BankDuplicateListResponse{Data: out})
}

func (h *Handler) MergeBankTransactions(c *gin.Context, id string) {
	var body genbank.BankMergeInput
	if !bind(c, &body) {
		return
	}
	if body.DuplicateId == "" {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "duplicate_id is required")
		return
	}
	t, err := h.svc.Merge(c.Request.Context(), id, body.DuplicateId)
	h.transaction(c, http.StatusOK, t, err)
}

func (h *Handler) GetBankBalanceCheck(c *gin.Context, id string) {
	chk, err := h.svc.BalanceCheck(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	types, err := h.svc.UnusableBalanceTypes(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	res := genbank.BankBalanceCheckResult{UnusableBalanceTypes: append([]string{}, types...)}
	if chk != nil {
		res.Check = &genbank.BankBalanceCheck{ReportedMinor: chk.Reported.AmountMinor, ReportedOn: openapi_types.Date{Time: chk.Reported.On},
			OwnMinor: chk.OwnMinor, DifferenceMinor: chk.Difference}
	}
	c.JSON(http.StatusOK, genbank.BankBalanceCheckResponse{Data: res})
}

// ImportBankStatement imports a statement file; a CSV's column mapping
// for its own account may come along (csv_mapping) and is saved with the
// import (#231).
func (h *Handler) ImportBankStatement(c *gin.Context) {
	u, ok := readUpload(c)
	if !ok {
		return
	}
	var mapping *bankfile.CSVMapping
	if raw := c.Request.FormValue("csv_mapping"); raw != "" {
		m, err := csvMappingField(raw)
		if err != nil {
			fail(c, err)
			return
		}
		mapping = &m
	}
	list, err := h.svc.ImportWithMapping(c.Request.Context(), u, c.Request.FormValue("account_id"), mapping)
	h.imports(c, http.StatusCreated, list, err)
}

// bankSpec is the API's spec, loaded once.
var bankSpec = sync.OnceValues(genbank.GetSpec)

// csvMappingField reads a form field holding a CsvMapping as JSON, checked
// against the API's CsvMapping schema like the body of
// PUT /bank-accounts/{id}/csv-mapping.
func csvMappingField(raw string) (bankfile.CSVMapping, error) {
	spec, err := bankSpec()
	if err != nil {
		return bankfile.CSVMapping{}, err
	}
	var doc any
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return bankfile.CSVMapping{}, banking.ErrInvalidMapping
	}
	if err := spec.Components.Schemas["CsvMapping"].Value.VisitJSON(doc); err != nil {
		return bankfile.CSVMapping{}, banking.ErrInvalidMapping
	}
	var body genbank.CsvMapping
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		return bankfile.CSVMapping{}, banking.ErrInvalidMapping
	}
	return fromMapping(body), nil
}

func (h *Handler) UndoBankImport(c *gin.Context, id string) {
	if err := h.svc.UndoImport(c.Request.Context(), id); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) PreviewBankStatement(c *gin.Context) {
	u, ok := readUpload(c)
	if !ok {
		return
	}
	p, err := h.svc.Preview(c.Request.Context(), u.Data, c.Request.FormValue("account_id"))
	if err != nil {
		fail(c, err)
		return
	}
	rows := p.Rows
	if rows == nil {
		rows = [][]string{}
	}
	c.JSON(http.StatusOK, genbank.ImportPreviewResponse{Data: genbank.ImportPreview{
		Format: genbank.ImportFormat(p.Format), Delimiter: genbank.ImportPreviewDelimiter(delimiterName(p.Delimiter)), Rows: rows, Mapped: p.Mapped,
	}})
}

func readUpload(c *gin.Context) (appbanking.Upload, bool) {
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxForm)
	if err := c.Request.ParseMultipartForm(32 << 20); err != nil {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", banking.ErrFileTooLarge)
		} else {
			middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		}
		return appbanking.Upload{}, false
	}
	files := c.Request.MultipartForm.File["file"]
	if len(files) != 1 {
		middleware.Fail(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", "send one file")
		return appbanking.Upload{}, false
	}
	fh := files[0]
	if fh.Size > bankfile.MaxSize {
		middleware.FailErr(c, http.StatusRequestEntityTooLarge, "VALIDATION_ERROR", banking.ErrFileTooLarge)
		return appbanking.Upload{}, false
	}
	f, err := fh.Open()
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return appbanking.Upload{}, false
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, bankfile.MaxSize+1))
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return appbanking.Upload{}, false
	}
	return appbanking.Upload{Name: fh.Filename, Data: data}, true
}

func bind(c *gin.Context, v any) bool {
	if err := c.ShouldBindJSON(v); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return false
	}
	return true
}

func deref[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}

func accountInput(b genbank.BankAccountInput) banking.AccountInput {
	in := banking.AccountInput{Name: b.Name, Kind: banking.Kind(b.Kind), IBAN: deref(b.Iban), Currency: b.Currency,
		Active: b.Active, OpeningBalanceMinor: deref(b.OpeningBalanceMinor)}
	if b.Provider != nil {
		in.Provider = banking.Provider(*b.Provider)
	}
	if b.OpeningDate != nil {
		t := b.OpeningDate.Time
		in.OpeningDate = &t
	}
	return in
}

func txInput(b genbank.BankTransactionInput) banking.TransactionInput {
	return banking.TransactionInput{BookingDate: b.BookingDate.Time, AmountMinor: b.AmountMinor,
		CounterpartyName: deref(b.CounterpartyName), CounterpartyIBAN: deref(b.CounterpartyIban), Description: deref(b.Description)}
}

func date(t *time.Time) *openapi_types.Date {
	if t == nil {
		return nil
	}
	return &openapi_types.Date{Time: *t}
}

func toAccount(s banking.Summary) genbank.BankAccount {
	return genbank.BankAccount{
		Id: s.ID, Name: s.Name, Kind: genbank.AccountKind(s.Kind), Provider: genbank.Provider(s.Provider), Iban: s.IBAN,
		Currency: s.Currency, Active: s.Active, OpeningBalanceMinor: s.OpeningBalanceMinor, OpeningDate: date(s.OpeningDate),
		LedgerAccountId: s.LedgerAccountID, BalanceMinor: s.BalanceMinor, StatementBalanceMinor: s.StatementBalanceMinor,
		MissingOpeningMinor: s.MissingOpeningMinor, UnbookedMinor: s.UnbookedMinor, Transactions: s.Transactions, LastImportAt: s.LastImportAt,
		CreatedAt: s.CreatedAt, UpdatedAt: s.UpdatedAt,
	}
}

func toTransaction(t banking.Transaction, currency string) genbank.BankTransaction {
	return genbank.BankTransaction{
		Id: t.ID, AccountId: t.AccountID, BookingDate: openapi_types.Date{Time: t.BookingDate}, ValueDate: date(t.ValueDate),
		AmountMinor: t.AmountMinor, Currency: currency, CounterpartyName: t.CounterpartyName, CounterpartyIban: t.CounterpartyIBAN,
		Description: t.Description, BankReference: t.BankReference, Source: genbank.Source(t.Source), ImportId: t.ImportID, PayoutOf: t.PayoutOf,
		LinkedMinor: t.LinkedMinor, State: genbank.MatchState(t.State()), CreatedAt: t.CreatedAt,
	}
}

var delimiters = map[string]rune{"comma": ',', "semicolon": ';', "tab": '\t', "pipe": '|'}

func delimiterName(d string) string {
	for name, r := range delimiters {
		if string(r) == d {
			return name
		}
	}
	return ""
}

func fromMapping(b genbank.CsvMapping) bankfile.CSVMapping {
	return bankfile.CSVMapping{Delimiter: delimiters[string(b.Delimiter)], DecimalComma: b.DecimalComma, DateFormat: string(b.DateFormat),
		SkipRows: b.SkipRows, Date: b.DateColumn, Amount: b.AmountColumn, Debit: b.DebitColumn, Credit: b.CreditColumn,
		Counterparty: b.CounterpartyColumn, IBAN: b.IbanColumn, Description: b.DescriptionColumn, Reference: b.ReferenceColumn,
		Payout: b.PayoutColumn, Fee: b.FeeColumn, Type: b.TypeColumn}
}

func toMapping(m *bankfile.CSVMapping) *genbank.CsvMapping {
	if m == nil {
		return nil
	}
	return &genbank.CsvMapping{Delimiter: genbank.CsvMappingDelimiter(delimiterName(string(m.Delimiter))), DecimalComma: m.DecimalComma,
		DateFormat: genbank.DateFormat(m.DateFormat), SkipRows: m.SkipRows, DateColumn: m.Date, AmountColumn: m.Amount,
		DebitColumn: m.Debit, CreditColumn: m.Credit, CounterpartyColumn: m.Counterparty, IbanColumn: m.IBAN,
		DescriptionColumn: m.Description, ReferenceColumn: m.Reference, PayoutColumn: m.Payout, FeeColumn: m.Fee, TypeColumn: m.Type}
}
