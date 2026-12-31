// Package documents wires application/documents (PDFs and sending them)
// for the invoices, quotes and layouts handlers, and writes its answers.
package documents

import (
	"context"
	"errors"
	"fmt"
	appcustomfields "github.com/adirkuhn/commerceos/application/customfields"
	vatreturnhandler "github.com/adirkuhn/commerceos/infrastructure/handlers/vatreturn"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	appbookkeeping "github.com/adirkuhn/commerceos/application/bookkeeping"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appintegrations "github.com/adirkuhn/commerceos/application/integrations"
	appinvoices "github.com/adirkuhn/commerceos/application/invoices"
	applayouts "github.com/adirkuhn/commerceos/application/layouts"
	appmc "github.com/adirkuhn/commerceos/application/messagecenter"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	appoms "github.com/adirkuhn/commerceos/application/oms"
	appquotes "github.com/adirkuhn/commerceos/application/quotes"
	appsenders "github.com/adirkuhn/commerceos/application/senders"
	appsettings "github.com/adirkuhn/commerceos/application/settings"
	appworkflows "github.com/adirkuhn/commerceos/application/workflows"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/domain/invoices"
	"github.com/adirkuhn/commerceos/domain/messaging"
	"github.com/adirkuhn/commerceos/domain/oms"
	"github.com/adirkuhn/commerceos/domain/settings"
	"github.com/adirkuhn/commerceos/domain/vat"
	"github.com/adirkuhn/commerceos/infrastructure/contentdisposition"
	"github.com/adirkuhn/commerceos/infrastructure/einvoice/ubl"
	pmshandler "github.com/adirkuhn/commerceos/infrastructure/handlers/pms"
	"github.com/adirkuhn/commerceos/infrastructure/messaging/smtp"
	"github.com/adirkuhn/commerceos/infrastructure/messaging/tenantmail"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/pdf/docpdf"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

// NewService is the production documents service. mailer sends as the
// shop (infrastructure/messaging/tenantmail); onlineURL is the frontend's
// address, where customers answer quotes online.
func NewService(db *gorm.DB, outbox eventrecord.Enqueuer, mailer messaging.Client, onlineURL string) *appdocuments.Service {
	invoices := appinvoices.NewService(db, repositories.NewInvoiceRepo(db), repositories.NewCustomerRepo(db),
		orderLines{repositories.NewSalesOrderRepo(db), repositories.NewSalesOrderLineItemRepo(db)},
		repositories.NewVATCodeRepo(db), repositories.NewTenantSettingsRepo(db), outbox).
		WithReminders(repositories.NewInvoiceReminderRepo(db)).
		WithSends(repositories.NewInvoiceSendRepo(db)).
		WithOSS(vatreturnhandler.NewService(db, outbox)).
		// Whether an invoice's order was paid at checkout, so it gets no
		// reminders; nothing is recorded from here.
		WithOrderPayments(appinvoices.OrderPayments{Bookings: repositories.NewPaymentMethodRepo(db),
			Origins: appintegrations.NewSalesOrderOrigins(repositories.NewSalesOrderOriginRepo(db))})
	return appdocuments.NewService(appdocuments.Deps{
		DB:             db,
		Invoices:       invoices,
		Reminders:      invoices,
		PaidAtCheckout: invoices,
		Sends:          invoices,
		QuoteSends:     repositories.NewQuoteSendRepo(db),
		OrderSends:     repositories.NewSalesOrderSendRepo(db),
		QuoteOnline:    repositories.NewQuoteOnlineRepo(db),
		Notifier: appnotifications.NewDeliverNotificationUseCase(db, repositories.NewNotificationRepo(db),
			repositories.NewNotificationPreferencesRepo(db), repositories.NewOutboxRepository(db)),
		OnlineURL: onlineURL,
		EInvoice:  ublWriter{},
		Quotes:    appquotes.NewGetQuoteUseCase(db, repositories.NewQuoteRepo(db)),
		Orders: appoms.NewGetSalesOrderUseCase(db, repositories.NewSalesOrderRepo(db), repositories.NewSalesOrderLineItemRepo(db),
			repositories.NewSalesOrderPaymentRepo(db)),
		Catalog:   pmshandler.NewListPriceListUseCase(db),
		VATCodes:  appbookkeeping.NewListVATCodesUseCase(db, repositories.NewVATCodeRepo(db)),
		Customers: appcustomers.NewGetCustomerUseCase(db, repositories.NewCustomerRepo(db)),
		Company:   appsettings.NewGetCompanyProfileUseCase(db, repositories.NewCompanyProfileRepo(db)),
		Shop:      appsettings.NewGetTenantSettingsUseCase(db, repositories.NewTenantSettingsRepo(db)),
		Layouts:   applayouts.NewService(db, repositories.NewLayoutRepo(db), outbox),
		Senders:   appsenders.NewService(db, repositories.NewSenderIdentityRepo(db), outbox),
		Fields:    appcustomfields.NewService(db, repositories.NewCustomFieldRepo(db), outbox),
		Workflows: appworkflows.NewService(db, repositories.NewWorkflowRepo(db), outbox),
		Numbers:   repositories.NewInvoiceRepo(db),
		Renderer:  docpdf.Renderer{},
		Mailer:    mailer,
		History:   appmc.NewRecordSentEmailUseCase(db, repositories.NewSentEmailRepo(db), outbox),
		Receipts:  appmc.NewReadReceiptStamper(db, repositories.NewReadReceiptSettingsRepo(db)),
		Outbox:    outbox,
		// The quote email's button in the shop's colour (#387).
		EmailLook: repositories.NewEmailLookRepo(),
		// The invoice, credit note and reminder emails are the shop's
		// Message Center templates (#409).
		Emails: appmc.NewComposeDocumentEmailUseCase(db, repositories.NewMessageTemplateRepo(db), repositories.NewCompanyProfileRepo(db),
			appsettings.NewGetTenantSettingsUseCase(db, repositories.NewTenantSettingsRepo(db))).WithEmailLook(repositories.NewEmailLookRepo()),
	})
}

// orderLines reads an order and its lines from their two repositories.
type orderLines struct {
	*repositories.SalesOrderRepo
	lines *repositories.SalesOrderLineItemRepo
}

func (o orderLines) ListAllBySalesOrder(ctx context.Context, id string) ([]oms.SalesOrderLineItem, error) {
	return o.lines.ListAllBySalesOrder(ctx, id)
}

// ublWriter writes an invoice's UBL file (infrastructure/einvoice/ubl).
type ublWriter struct{}

func (ublWriter) Write(inv invoices.Invoice, seller settings.CompanyProfile, codes []vat.Code, pdf *appdocuments.File) (*appdocuments.File, error) {
	in := ubl.Input{Invoice: inv, Seller: seller, Codes: codes}
	if pdf != nil {
		in.PDF = &ubl.File{Name: pdf.Name, Data: pdf.Data}
	}
	data, err := ubl.Write(in)
	if err != nil {
		return nil, err
	}
	// Named by the documents service, as the invoice's PDF.
	return &appdocuments.File{Data: data}, nil
}

// WritePDF answers with the file inline, named for saving.
func WritePDF(c *gin.Context, f *appdocuments.File) {
	c.Header("Content-Disposition", contentdisposition.Format("inline", f.Name))
	c.Data(http.StatusOK, "application/pdf", f.Data)
}

// SendError answers for what sending refused that the module's own error
// mapping does not know; handled reports whether it did.
func SendError(c *gin.Context, err error) (handled bool) {
	switch {
	case errors.Is(err, appdocuments.ErrInvalidRecipient), errors.Is(err, appdocuments.ErrSubjectRequired), errors.Is(err, appdocuments.ErrMessageTooLong),
		errors.Is(err, appdocuments.ErrNoEmail):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, docsend.ErrMethod), errors.Is(err, docsend.ErrNoRecipient), errors.Is(err, docsend.ErrInvalidRecipient),
		errors.Is(err, docsend.ErrTooManyRecipients), errors.Is(err, docsend.ErrSubject), errors.Is(err, docsend.ErrMessageTooLong),
		errors.Is(err, docsend.ErrTime), errors.Is(err, docsend.ErrOnlineByEmail), errors.Is(err, docsend.ErrKey):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, docsend.ErrNotWaiting), errors.Is(err, docsend.ErrKeyReused):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	case errors.Is(err, docsend.ErrNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, ErrMailFailed):
		log.Printf("documents: send failed: %v", err)
		middleware.Fail(c, http.StatusBadGateway, "DOCUMENT_SEND_FAILED", "the mail server did not take the email")
	default:
		return false
	}
	return true
}

// ErrMailFailed marks an email the mail server refused (see Mailer).
var ErrMailFailed = errors.New("mail server refused the email")

// NewMailer sends as the current shop, marking a refused email with
// ErrMailFailed. platform is the platform's own SMTP client, used when
// the shop has no email connection.
func NewMailer(db *gorm.DB, encryptionSecret string, platform messaging.Client) messaging.Client {
	return marking{tenantmail.New(db, repositories.NewConnectionRepo(db), encryptionSecret, smtp.NewClientFactory(), platform)}
}

type marking struct{ inner messaging.Client }

// SenderAddress is the address the shop's email goes out as.
func (m marking) SenderAddress(ctx context.Context) (string, error) {
	return messaging.SenderAddressOf(ctx, m.inner)
}

func (m marking) Send(ctx context.Context, msg messaging.Message) error {
	err := m.inner.Send(ctx, msg)
	switch {
	case err == nil:
		return nil
	case errors.Is(err, appdocuments.ErrNoEmail):
		return err
	}
	return fmt.Errorf("%w: %v", ErrMailFailed, err)
}

// NoEmail is the platform client when the platform sends no email: a
// shop without its own email connection is told so, rather than the
// email silently going nowhere.
type NoEmail struct{}

func (NoEmail) Send(context.Context, messaging.Message) error { return appdocuments.ErrNoEmail }
