package events

// Exchange-rate actions (backend/application/fx). Rates are public market
// figures, never personal data. A rate's entity_id is its currency code.
var (
	ExchangeRateSet = defineAction("fx.exchange_rate.set",
		"A hand-typed exchange rate was set for a day (changes: rate_micros, before is null for a new day; data: rate_date, base_currency).")
	ExchangeRateDeleted = defineAction("fx.exchange_rate.deleted",
		"A hand-typed exchange rate was removed (data: rate_date, base_currency, rate_micros: the removed rate).")
	FXSettingsUpdated = defineAction("fx.settings.updated",
		"A shop switched the ECB reference rates on or off; entity_id is the tenant (data: ecb_enabled).")
	ECBRatesFetched = defineAction("fx.ecb_rates.fetched",
		"New ECB reference rates were saved for a shop; entity_id is the tenant (data: from_date, to_date, days, rates, base_currency).")
	ECBRatesFailed = defineAction("fx.ecb_rates.failed",
		"The ECB reference rates could not be taken for a shop, at most once a day; entity_id is the tenant (data: reason: unavailable, invalid_feed or base_not_published).")
)
