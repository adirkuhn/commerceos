package customers

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	gencustomers "github.com/adirkuhn/commerceos/api/customers"
	appcustomers "github.com/adirkuhn/commerceos/application/customers"
	appnotifications "github.com/adirkuhn/commerceos/application/notifications"
	appparties "github.com/adirkuhn/commerceos/application/parties"
	appwhatsapp "github.com/adirkuhn/commerceos/application/whatsapp"
	customersDomain "github.com/adirkuhn/commerceos/domain/customers"
	"github.com/adirkuhn/commerceos/domain/messaging"
	whatsappDomain "github.com/adirkuhn/commerceos/domain/whatsapp"
	"github.com/adirkuhn/commerceos/infrastructure/emailcompose"
	"github.com/adirkuhn/commerceos/infrastructure/evolutionapi"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
	"github.com/adirkuhn/commerceos/internal/patch"
)

// ── Use-case interfaces (defined at point of use — ISP) ───────────────────────

type listCustomersUC interface {
	Execute(ctx context.Context) ([]customersDomain.Customer, error)
}
type createCustomerUC interface {
	Execute(ctx context.Context, in appcustomers.CreateCustomerInput) (*customersDomain.Customer, error)
}
type updateCustomerUC interface {
	Execute(ctx context.Context, in appcustomers.UpdateCustomerInput) (*customersDomain.Customer, error)
}
type getCustomerUC interface {
	Execute(ctx context.Context, id string) (*customersDomain.Customer, error)
}
type deleteCustomerUC interface {
	Execute(ctx context.Context, id string) error
}
type listCustomerWhatsAppMessagesUC interface {
	Execute(ctx context.Context, customerID string) ([]whatsappDomain.Message, error)
}

// ── Handler ───────────────────────────────────────────────────────────────────

type Handler struct {
	dedupe                       partyDedupe
	companyNames                 companyNames
	languages                    customerLanguages
	contact                      contactPreferences
	phones                       phoneUseCases
	emailChanges                 emailChangeUseCases
	listCustomers                listCustomersUC
	createCustomer               createCustomerUC
	updateCustomer               updateCustomerUC
	deleteCustomer               deleteCustomerUC
	listCustomerWhatsAppMessages listCustomerWhatsAppMessagesUC
	getCustomer                  getCustomerUC
	contactPersons               ContactPersonUseCases
	shippingAddresses            ShippingAddressUseCases
}

func NewHandler(
	listCustomers listCustomersUC, createCustomer createCustomerUC, updateCustomer updateCustomerUC, deleteCustomer deleteCustomerUC,
	listCustomerWhatsAppMessages listCustomerWhatsAppMessagesUC,
	getCustomer getCustomerUC,
) *Handler {
	return &Handler{
		listCustomers: listCustomers, createCustomer: createCustomer, updateCustomer: updateCustomer, deleteCustomer: deleteCustomer,
		listCustomerWhatsAppMessages: listCustomerWhatsAppMessages, getCustomer: getCustomer,
	}
}

var _ gencustomers.ServerInterface = (*Handler)(nil)

// Register is the production wiring: creates the repo + use cases, then
// mounts the generated routes (matching the OpenAPI spec exactly).
// EmailChanges is what email change requests need (#344): mail sends the
// confirmation link and the notice to the old address through the shop's
// own email connection; frontendBaseURL is where the link opens.
func EmailChanges(db *gorm.DB, mail messaging.Client, frontendBaseURL string) appcustomers.EmailChangeDeps {
	return appcustomers.EmailChangeDeps{DB: db, Customers: repositories.NewCustomerRepo(db), Requests: repositories.NewCustomerEmailChangeRepo(),
		History: repositories.NewCustomerContactChangeRepo(), Mail: mail, Outbox: repositories.NewOutboxRepository(db), LinkBase: frontendBaseURL,
		Languages: repositories.NewReplyLanguages(db), Emails: emailcompose.New(db),
		Notifier: appnotifications.NewDeliverNotificationUseCase(db, repositories.NewNotificationRepo(db), repositories.NewNotificationPreferencesRepo(db),
			repositories.NewOutboxRepository(db))}
}

// Register serves the customer routes; encryptionSecret opens the shop's
// WhatsApp connection to send one-time codes.
func Register(rg gin.IRouter, db *gorm.DB, encryptionSecret string, emailChanges appcustomers.EmailChangeDeps) {
	customerRepo := repositories.NewCustomerRepo(db)
	personRepo := repositories.NewCustomerContactPersonRepo(db)
	addressRepo := repositories.NewCustomerShippingAddressRepo(db)
	outboxRepo := repositories.NewOutboxRepository(db)

	h := NewHandler(
		appcustomers.NewListCustomersUseCase(db, customerRepo),
		appcustomers.NewCreateCustomerUseCase(db, customerRepo, outboxRepo).WithContactPersons(personRepo),
		appcustomers.NewUpdateCustomerUseCase(db, customerRepo, addressRepo, outboxRepo),
		appcustomers.NewDeleteCustomerUseCase(db, customerRepo, outboxRepo),
		appcustomers.NewListCustomerWhatsAppMessagesUseCase(db, repositories.NewWhatsAppMessageRepo(db)),
		appcustomers.NewGetCustomerUseCase(db, customerRepo),
	).WithContactPersons(ContactPersonUseCases{
		List:   appcustomers.NewListContactPersonsUseCase(db, customerRepo, personRepo).Execute,
		Add:    appcustomers.NewAddContactPersonUseCase(db, customerRepo, personRepo, outboxRepo).Execute,
		Update: appcustomers.NewUpdateContactPersonUseCase(db, personRepo, outboxRepo).Execute,
		Remove: appcustomers.NewRemoveContactPersonUseCase(db, personRepo, outboxRepo).Execute,
	})
	addresses := appcustomers.ShippingAddressDeps{DB: db, Customers: customerRepo, Addresses: addressRepo, Outbox: outboxRepo}
	h.WithShippingAddresses(ShippingAddressUseCases{
		List:       appcustomers.NewListShippingAddressesUseCase(addresses).Execute,
		Add:        appcustomers.NewAddShippingAddressUseCase(addresses).Execute,
		Update:     appcustomers.NewUpdateShippingAddressUseCase(addresses).Execute,
		Remove:     appcustomers.NewRemoveShippingAddressUseCase(addresses).Execute,
		SetDefault: appcustomers.NewSetDefaultShippingAddressUseCase(addresses).Execute,
	})
	h.WithDedupe(newPartyService(db, customerRepo, repositories.NewSupplierRepo(db), outboxRepo))
	h.WithCompanyNames(appcustomers.NewCompanyNamesFromBillingUseCase(db, customerRepo, outboxRepo))
	h.WithLanguages(appcustomers.NewCustomerLanguageUseCase(db, customerRepo, outboxRepo))
	contactChanges := repositories.NewCustomerContactChangeRepo()
	h.WithContactPreferences(appcustomers.NewSetContactPreferenceUseCase(db, customerRepo, contactChanges, outboxRepo),
		appcustomers.NewListContactChangesUseCase(db, customerRepo, contactChanges))
	phones := phoneDeps(db, encryptionSecret)
	h.WithPhones(appcustomers.NewSendPhoneCodeUseCase(phones), appcustomers.NewConfirmPhoneUseCase(phones),
		appcustomers.NewStopWhatsAppUseCase(phones), appcustomers.NewCreatePhoneLinkUseCase(phones))
	h.WithEmailChanges(appcustomers.NewRequestEmailChangeUseCase(emailChanges), appcustomers.NewDecideEmailChangeUseCase(emailChanges),
		appcustomers.NewEmailChangesQuery(emailChanges))
	gencustomers.RegisterHandlers(rg, h)
}

// phoneDeps is what confirming a WhatsApp number needs; encryptionSecret
// opens the shop's WhatsApp connection.
func phoneDeps(db *gorm.DB, encryptionSecret string) appcustomers.PhoneDeps {
	phones := appcustomers.PhoneDeps{DB: db, Customers: repositories.NewCustomerRepo(db), Verifications: repositories.NewCustomerPhoneVerificationRepo(),
		Changes: repositories.NewCustomerContactChangeRepo(), Outbox: repositories.NewOutboxRepository(db),
		Languages: repositories.NewReplyLanguages(db),
	}
	texts := appwhatsapp.NewTextSender(db, repositories.NewConnectionRepo(db), evolutionapi.NewClientFactory(), encryptionSecret)
	phones.WhatsApp, phones.Shop = texts, texts
	return phones
}

// ChannelContacts is the production wiring of the contact API for a
// shop's own server (#344); emailChanges.Mail also sends WhatsApp links,
// missing fetches an order not imported yet from the shop (#384).
func ChannelContacts(db *gorm.DB, encryptionSecret string, emailChanges appcustomers.EmailChangeDeps, missing MissingOrders) *appcustomers.ChannelContacts {
	customers := repositories.NewCustomerRepo(db)
	phones := phoneDeps(db, encryptionSecret)
	return appcustomers.NewChannelContacts(appcustomers.ChannelContactDeps{
		DB: db, Customers: customers, Orders: OrderCustomers{Orders: repositories.NewSalesOrderRepo(db)}, MissingOrders: missing,
		Preference:  appcustomers.NewSetContactPreferenceUseCase(db, customers, repositories.NewCustomerContactChangeRepo(), repositories.NewOutboxRepository(db)),
		EmailChange: appcustomers.NewRequestEmailChangeUseCase(emailChanges),
		PhoneLink:   appcustomers.NewCreatePhoneLinkUseCase(phones),
		Stop:        appcustomers.NewStopWhatsAppUseCase(phones),
		Shop:        phones.Shop, Mail: emailChanges.Mail, Languages: phones.Languages, Emails: emailChanges.Emails,
	})
}

// newPartyService lists and merges customers and suppliers stored twice.
func newPartyService(db *gorm.DB, customers *repositories.CustomerRepo, suppliers *repositories.SupplierRepo,
	outbox *repositories.OutboxRepository) *appparties.Service {
	return appparties.NewService(appparties.Deps{DB: db, Store: repositories.NewPartyRepo(db), Customers: customers,
		Suppliers: suppliers, Locks: repositories.NewPeriodsRepo(db), Outbox: outbox})
}

// ── Route handlers ───────────────────────────────────────────────────────────

func (h *Handler) ListCustomers(c *gin.Context) {
	list, err := h.listCustomers.Execute(c.Request.Context())
	if err := mapError(c, err); err != nil {
		return
	}
	resp := make([]gencustomers.Customer, len(list))
	for i, cust := range list {
		resp[i] = toGenCustomer(cust)
	}
	c.JSON(http.StatusOK, gencustomers.CustomerListResponse{Data: &resp})
}

func (h *Handler) CreateCustomer(c *gin.Context) {
	var req gencustomers.CreateCustomerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	customerType, ok := customerTypeFrom(req.CustomerType)
	if !ok {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", customersDomain.ErrInvalidCustomerType)
		return
	}
	cust, err := h.createCustomer.Execute(c.Request.Context(), appcustomers.CreateCustomerInput{
		WooCustomerID: req.WooCustomerId, CompanyName: strPtrOr(req.CompanyName), ClientNumber: strPtrOr(req.ClientNumber),
		KVKNumber: strPtrOr(req.KvkNumber), VATNumber: strPtrOr(req.VatNumber), Type: valueOr(customerType),
		ContactPersons: toContactPersonInputs(req.ContactPersons), Email: strPtrOr(req.Email), FirstName: strPtrOr(req.FirstName), LastName: strPtrOr(req.LastName),
		Username: strPtrOr(req.Username), Role: strPtrOr(req.Role), Billing: toDomainAddress(req.Billing), Shipping: toDomainAddress(req.Shipping),
		ShipToBilling: boolPtrOr(req.ShipToBilling), AvatarURL: strPtrOr(req.AvatarUrl), CustomerNote: strPtrOr(req.CustomerNote),
		Invoicing: valueOr(toDomainInvoicing(req.Invoicing)),
	})
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenCustomer(*cust)
	c.JSON(http.StatusCreated, gencustomers.CustomerResponse{Data: &resp})
}

// UpdateCustomer is a partial update: a property the body leaves out keeps
// its saved value; null clears woo_customer_id.
func (h *Handler) UpdateCustomer(c *gin.Context, id gencustomers.Id) {
	raw, err := c.GetRawData()
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	var req gencustomers.UpdateCustomerRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	keys, err := patch.Keys(raw)
	if err != nil {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
		return
	}
	customerType, ok := customerTypeFrom(req.CustomerType)
	if !ok {
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", customersDomain.ErrInvalidCustomerType)
		return
	}
	cust, err := h.updateCustomer.Execute(c.Request.Context(), appcustomers.UpdateCustomerInput{
		ID: id, WooCustomerID: patch.From(keys, "woo_customer_id", req.WooCustomerId), Type: customerType,
		CompanyName: req.CompanyName, ClientNumber: req.ClientNumber, KVKNumber: req.KvkNumber, VATNumber: req.VatNumber,
		Email:         patch.From(keys, "email", strPtrOr(req.Email)),
		FirstName:     patch.From(keys, "first_name", strPtrOr(req.FirstName)),
		LastName:      patch.From(keys, "last_name", strPtrOr(req.LastName)),
		Username:      patch.From(keys, "username", strPtrOr(req.Username)),
		Role:          patch.From(keys, "role", strPtrOr(req.Role)),
		Billing:       patch.From(keys, "billing", toDomainAddress(req.Billing)),
		Shipping:      toDomainAddressPtr(req.Shipping),
		ShipToBilling: req.ShipToBilling,
		AvatarURL:     patch.From(keys, "avatar_url", strPtrOr(req.AvatarUrl)),
		CustomerNote:  patch.From(keys, "customer_note", strPtrOr(req.CustomerNote)),
		Invoicing:     toDomainInvoicing(req.Invoicing),
	})
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenCustomer(*cust)
	c.JSON(http.StatusOK, gencustomers.CustomerResponse{Data: &resp})
}

func (h *Handler) GetCustomer(c *gin.Context, id gencustomers.Id) {
	cust, err := h.getCustomer.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := toGenCustomer(*cust)
	c.JSON(http.StatusOK, gencustomers.CustomerResponse{Data: &resp})
}

func (h *Handler) DeleteCustomer(c *gin.Context, id gencustomers.Id) {
	err := h.deleteCustomer.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	c.JSON(http.StatusOK, gencustomers.EmptyResponse{})
}

func (h *Handler) ListCustomerWhatsAppMessages(c *gin.Context, id gencustomers.Id) {
	list, err := h.listCustomerWhatsAppMessages.Execute(c.Request.Context(), id)
	if err := mapError(c, err); err != nil {
		return
	}
	resp := make([]gencustomers.WhatsAppMessage, len(list))
	for i, m := range list {
		resp[i] = gencustomers.WhatsAppMessage{
			Id: m.ID, PhoneE164: m.PhoneE164, Direction: gencustomers.WhatsAppMessageDirection(m.Direction),
			Body: m.Body, CreatedAt: m.CreatedAt,
		}
	}
	c.JSON(http.StatusOK, gencustomers.WhatsAppMessageListResponse{Data: &resp})
}

// ── Helpers ───────────────────────────────────────────────────────────────────

func strPtrOr(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func boolPtrOr(b *bool) bool {
	if b == nil {
		return false
	}
	return *b
}

func toDomainAddress(a *gencustomers.Address) customersDomain.Address {
	if a == nil {
		return customersDomain.Address{}
	}
	return customersDomain.Address{
		FirstName: strPtrOr(a.FirstName), LastName: strPtrOr(a.LastName), Company: strPtrOr(a.Company),
		Address1: strPtrOr(a.Address1), Address2: strPtrOr(a.Address2), City: strPtrOr(a.City),
		State: strPtrOr(a.State), Postcode: strPtrOr(a.Postcode), Country: strPtrOr(a.Country),
		Email: strPtrOr(a.Email), Phone: strPtrOr(a.Phone),
	}
}

// toDomainAddressPtr keeps a left-out address nil.
func toDomainAddressPtr(a *gencustomers.Address) *customersDomain.Address {
	if a == nil {
		return nil
	}
	out := toDomainAddress(a)
	return &out
}

func toGenAddress(a customersDomain.Address) gencustomers.Address {
	return gencustomers.Address{
		FirstName: &a.FirstName, LastName: &a.LastName, Company: &a.Company,
		Address1: &a.Address1, Address2: &a.Address2, City: &a.City,
		State: &a.State, Postcode: &a.Postcode, Country: &a.Country,
		Email: &a.Email, Phone: &a.Phone,
	}
}

func toGenCustomer(cust customersDomain.Customer) gencustomers.Customer {
	billing := toGenAddress(cust.Billing)
	shipping := toGenAddress(cust.Shipping)
	return gencustomers.Customer{
		Id: cust.ID, TenantId: cust.TenantID, WooCustomerId: cust.WooCustomerID,
		CustomerType: gencustomers.CustomerType(cust.TypeOrPrivate()), DisplayName: cust.DisplayName(),
		CompanyName: cust.CompanyName, ClientNumber: cust.ClientNumber, KvkNumber: cust.KVKNumber, VatNumber: cust.VATNumber,
		Email: cust.Email, FirstName: cust.FirstName, LastName: cust.LastName,
		Username: &cust.Username, Role: &cust.Role, Billing: &billing, Shipping: &shipping,
		ShipToBilling: cust.ShipToBilling, IsPayingCustomer: cust.IsPayingCustomer, AvatarUrl: &cust.AvatarURL, CustomerNote: &cust.CustomerNote,
		Invoicing:       toGenInvoicing(cust.Invoicing),
		TrackingChannel: gencustomers.TrackingChannel(cust.Tracking()), WhatsappNumber: cust.PhoneE164, WhatsappConfirmed: cust.PhoneConfirmed(),
		DateCreated: cust.DateCreated, DateModified: cust.DateModified,
	}
}

func toDomainInvoicing(in *gencustomers.CustomerInvoicing) *customersDomain.Invoicing {
	if in == nil {
		return nil
	}
	return &customersDomain.Invoicing{
		Attention: in.Attention, ReminderEmail: in.ReminderEmail, IBAN: in.Iban,
		PaymentTermDays: in.PaymentTermDays, Language: string(in.Language), WorkflowID: in.WorkflowId,
	}
}

func toGenInvoicing(i customersDomain.Invoicing) gencustomers.CustomerInvoicing {
	return gencustomers.CustomerInvoicing{
		Attention: i.Attention, ReminderEmail: i.ReminderEmail, Iban: i.IBAN,
		PaymentTermDays: i.PaymentTermDays, Language: gencustomers.CustomerInvoicingLanguage(i.Language), WorkflowId: i.WorkflowID,
	}
}

func mapError(c *gin.Context, err error) error {
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, customersDomain.ErrCustomerNotFound), errors.Is(err, customersDomain.ErrContactPersonNotFound),
		errors.Is(err, customersDomain.ErrShippingAddressNotFound), errors.Is(err, customersDomain.ErrEmailChangeNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, customersDomain.ErrCustomerUnidentified), errors.Is(err, customersDomain.ErrCompanyNameRequired),
		errors.Is(err, customersDomain.ErrInvalidCustomerType), errors.Is(err, customersDomain.ErrContactPersonNameRequired),
		errors.Is(err, customersDomain.ErrInvalidTrackingChannel),
		errors.Is(err, customersDomain.ErrShippingAddressLineRequired), errors.Is(err, customersDomain.ErrShippingLabelTooLong),
		errors.Is(err, customersDomain.ErrTooManyShippingAddresses),
		errors.Is(err, customersDomain.ErrInvalidIBAN), errors.Is(err, customersDomain.ErrInvalidReminderEmail),
		errors.Is(err, customersDomain.ErrInvalidPaymentTerm), errors.Is(err, customersDomain.ErrInvalidDocumentLanguage),
		errors.Is(err, customersDomain.ErrUnknownWorkflow),
		errors.Is(err, customersDomain.ErrInvalidEmail), errors.Is(err, customersDomain.ErrEmailRequired), errors.Is(err, customersDomain.ErrEmailUnchanged):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	case errors.Is(err, customersDomain.ErrDuplicateWooCustomerID), errors.Is(err, customersDomain.ErrDuplicateClientNumber),
		errors.Is(err, customersDomain.ErrEmailChangeNotPending), errors.Is(err, customersDomain.ErrEmailChangeNotConfirmed),
		errors.Is(err, customersDomain.ErrEmailChangeClosed), errors.Is(err, customersDomain.ErrEmailChangeExpired):
		middleware.FailErr(c, http.StatusConflict, "CONFLICT", err)
	default:
		log.Printf("customers: unhandled error: %v", err)
		middleware.Fail(c, http.StatusInternalServerError, "INTERNAL", "internal server error")
	}
	return err
}

// customerTypeFrom reads an optional customer_type; false for an unknown one.
func customerTypeFrom(t *gencustomers.CustomerType) (*customersDomain.Type, bool) {
	if t == nil {
		return nil, true
	}
	v := customersDomain.Type(*t)
	return &v, v.Valid()
}

func valueOr[T any](p *T) T {
	var zero T
	if p == nil {
		return zero
	}
	return *p
}
