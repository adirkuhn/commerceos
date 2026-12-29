package customers

import (
	"github.com/adirkuhn/commerceos/domain/errs"
)

var (
	ErrCustomerNotFound = errs.New("CUSTOMER_NOT_FOUND", "customer not found")
	// ErrCustomerUnidentified: email is optional, but a customer needs
	// something to be told apart by (see Customer.Identifiable).
	ErrCustomerUnidentified = errs.New("CUSTOMER_UNIDENTIFIED", "a customer needs a name, a company, an email or a phone number")
	ErrCompanyNameRequired  = errs.New("CUSTOMER_COMPANY_NAME_REQUIRED", "a company customer needs a company name")
	ErrInvalidCustomerType  = errs.New("CUSTOMER_INVALID_TYPE", "a customer is a company or private")
	// ErrInvalidTrackingChannel: tracking messages go by email, WhatsApp
	// or both (#344).
	ErrInvalidTrackingChannel = errs.New("CUSTOMER_INVALID_TRACKING_CHANNEL", "tracking messages go by email, WhatsApp or both")
	// A WhatsApp number and its one-time codes (#344).
	ErrInvalidPhone              = errs.New("CUSTOMER_INVALID_PHONE", "enter the number with its country code, for example +31 6 12345678")
	ErrPhoneInUse                = errs.New("CUSTOMER_PHONE_IN_USE", "this number belongs to another customer")
	ErrPhoneVerificationNotFound = errs.New("CUSTOMER_PHONE_VERIFICATION_NOT_FOUND", "code not found")
	ErrPhoneCodeWrong            = errs.New("CUSTOMER_PHONE_CODE_WRONG", "the code is not right")
	ErrPhoneCodeExpired          = errs.New("CUSTOMER_PHONE_CODE_EXPIRED", "the code expired; send a new one")
	ErrPhoneCodeUsed             = errs.New("CUSTOMER_PHONE_CODE_USED", "the code was used already")
	ErrPhoneCodeTooManyAttempts  = errs.New("CUSTOMER_PHONE_CODE_TOO_MANY_ATTEMPTS", "too many wrong codes; send a new one")
	ErrPhoneCodeRateLimited      = errs.New("CUSTOMER_PHONE_CODE_RATE_LIMITED", "too many codes sent; try again in an hour")
	ErrPhoneLinkRateLimited      = errs.New("CUSTOMER_PHONE_LINK_RATE_LIMITED", "too many WhatsApp links for this customer; try again in an hour")
	ErrWhatsAppNotConnected      = errs.New("CUSTOMER_WHATSAPP_NOT_CONNECTED", "WhatsApp is not connected for this shop")
	ErrWhatsAppShopNumberMissing = errs.New("CUSTOMER_WHATSAPP_SHOP_NUMBER_MISSING", "enter the shop's WhatsApp number in the WhatsApp connection first")
	// An email address and requests to change it (#344).
	ErrInvalidEmail            = errs.New("CUSTOMER_INVALID_EMAIL", "enter a valid email address")
	ErrEmailRequired           = errs.New("CUSTOMER_EMAIL_REQUIRED", "a customer's email cannot be removed: carriers need it")
	ErrEmailUnchanged          = errs.New("CUSTOMER_EMAIL_UNCHANGED", "this is already the customer's email")
	ErrEmailChangeNotFound     = errs.New("CUSTOMER_EMAIL_CHANGE_NOT_FOUND", "email change not found")
	ErrEmailChangeNotPending   = errs.New("CUSTOMER_EMAIL_CHANGE_NOT_PENDING", "this email change was confirmed or closed already")
	ErrEmailChangeExpired      = errs.New("CUSTOMER_EMAIL_CHANGE_EXPIRED", "the confirmation link expired; ask for a new one")
	ErrEmailChangeNotConfirmed = errs.New("CUSTOMER_EMAIL_CHANGE_NOT_CONFIRMED", "the customer has not confirmed the new address yet")
	ErrEmailChangeClosed       = errs.New("CUSTOMER_EMAIL_CHANGE_CLOSED", "this email change is closed")
	// ErrDuplicateClientNumber: client numbers are unique per tenant.
	ErrDuplicateClientNumber       = errs.New("CUSTOMER_DUPLICATE_CLIENT_NUMBER", "another customer already has this client number")
	ErrContactPersonNotFound       = errs.New("CONTACT_PERSON_NOT_FOUND", "contact person not found")
	ErrContactPersonNameRequired   = errs.New("CONTACT_PERSON_NAME_REQUIRED", "a contact person needs a first or last name")
	ErrShippingAddressNotFound     = errs.New("CUSTOMER_SHIPPING_ADDRESS_NOT_FOUND", "shipping address not found")
	ErrShippingAddressLineRequired = errs.New("CUSTOMER_SHIPPING_ADDRESS_LINE_REQUIRED", "a shipping address needs an address line")
	ErrShippingLabelTooLong        = errs.New("CUSTOMER_SHIPPING_ADDRESS_LABEL_TOO_LONG", "a shipping address label is at most 60 characters")
	ErrTooManyShippingAddresses    = errs.New("CUSTOMER_SHIPPING_ADDRESS_LIMIT", "a customer has at most 20 shipping addresses")
	// ErrDuplicateWooCustomerID guards Customer.WooCustomerID: at most one
	// customer per tenant may be linked to a given Woo customer
	// (customers_tenant_woo_customer_id_idx). Application code should
	// pre-check via Repository.FindByWooCustomerID (see
	// application/channels.ImportWooCustomersUseCase); this is the
	// database-level backstop for the race between that check and Create.
	ErrDuplicateWooCustomerID = errs.New("CUSTOMER_DUPLICATE_WOO_ID", "woo customer id already linked to another customer")
)
