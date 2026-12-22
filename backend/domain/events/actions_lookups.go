package events

// Company lookups (backend/application/lookups): VIES VAT number checks
// and KVK register searches. Never the KVK key, a VAT number, a search
// term or what a lookup found.
var (
	LookupSettingsUpdated = defineAction("settings.lookup_settings.updated",
		"A shop's company lookup settings were changed; entity_id is the tenant (data: vies_enabled, kvk_enabled, kvk_environment, kvk_key_set, kvk_website_enabled, change: settings, kvk_key_set, kvk_key_removed, kvk_website_enabled or kvk_website_disabled; changes: the fields changed, before and after). Never the key.")
	VATCheckRecorded = defineAction("settings.vat_check.recorded",
		"A VAT number was checked with VIES and its answer kept; entity_id is the tenant (data: country, valid). Never the number, name or address.")
)
