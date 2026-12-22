package lookups

import "github.com/adirkuhn/commerceos/domain/errs"

var (
	ErrForbidden        = errs.New("LOOKUP_SETTINGS_ADMIN_ONLY", "only an owner or admin can change the lookup settings")
	ErrKVKEnvironment   = errs.New("KVK_INVALID_ENVIRONMENT", "the KVK environment is production or test")
	ErrKVKKeyInvalid    = errs.New("KVK_INVALID_KEY", "the KVK API key is the key KVK gave you, without spaces")
	ErrVIESOff          = errs.New("VIES_OFF", "VAT number checks are off; an owner or admin can switch them on in Settings")
	ErrVIESRateLimited  = errs.New("VIES_RATE_LIMITED", "too many VAT number checks at once; wait a minute and try again")
	ErrVIESUnavailable  = errs.New("VIES_UNAVAILABLE", "VIES could not check the number right now; try again later")
	ErrVATNumberInvalid = errs.New("VAT_NUMBER_INVALID", "a VAT number starts with the 2-letter code of an EU country, followed by 2-12 letters or digits")
	ErrVATCheckNotFound = errs.New("VAT_CHECK_NOT_FOUND", "this VAT number was never checked")
	ErrKVKOff           = errs.New("KVK_OFF", "KVK lookups are off; an owner or admin can switch them on in Settings")
	ErrKVKNotSetUp      = errs.New("KVK_NOT_SET_UP", "KVK lookups need the shop's KVK API key; an owner or admin can add it in Settings")
	ErrKVKKeyRejected   = errs.New("KVK_KEY_REJECTED", "KVK refused the API key; check it in Settings")
	ErrKVKRateLimited   = errs.New("KVK_RATE_LIMITED", "too many KVK lookups at once; wait a minute and try again")
	ErrKVKUnavailable   = errs.New("KVK_UNAVAILABLE", "KVK could not be reached right now; try again later")
	ErrKVKBlocked       = errs.New("KVK_BLOCKED", "the KVK website refused the search or answered something other than results; fill in the details by hand")
	ErrKVKNotFound      = errs.New("KVK_NOT_FOUND", "KVK has no business with this number")
	ErrKVKQueryInvalid  = errs.New("KVK_QUERY_INVALID", "search for a KVK number of 8 digits or a name of 2-100 characters")
	ErrKVKNumberInvalid = errs.New("KVK_NUMBER_INVALID", "a KVK number has 8 digits and an establishment number 12")
)
