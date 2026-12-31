package events

// Integration actions (backend/application/integrations). Credentials,
// API keys and webhook secrets never appear in an event -- only that they
// changed.
var (
	ConnectionDisconnected = defineAction("integrations.connection.disconnected",
		"A third-party connection (WooCommerce, Bol, MyParcel, WhatsApp, ...) was removed. data: provider.")
	ConnectionUpdated = defineAction("integrations.connection.updated",
		"A connection's settings changed (changes: default_currency, default_warehouse_id, bol_economic_operator_id, bol_delivery_code, bol_shipping_cost_minor_units, whatsapp_test_mode_enabled, whatsapp_test_phone, whatsapp_shop_phone, whatsapp_ai_parsing_enabled, whatsapp_assistant_enabled, base_url, instance_name, customer_code, customer_number, sandbox, api_key -- \"changed\" only, never the key). data: provider.")
	ConnectionTested = defineAction("integrations.connection.tested",
		"A connection's credentials were tested against the provider (changes: status). data: provider, succeeded.")
	ConnectionWebhookSecretSet = defineAction("integrations.connection.webhook_secret_set",
		"A connection's webhook signing secret was set or rotated (the secret itself is never in the event). data: provider.")
	ConnectionWebhookRegistered = defineAction("integrations.connection.webhook_registered",
		"CommerceOS created a payment connection's webhook endpoint at the provider (Stripe, Revolut) and saved the signing secret it returned (never in the event). data: provider.")
	ConnectionWebhookUnregistered = defineAction("integrations.connection.webhook_unregistered",
		"A disconnected payment connection's webhook endpoint was removed at the provider. data: provider.")
	ProviderWebhookCreated = defineAction("integrations.provider_webhook.created",
		"CommerceOS subscribed to a provider webhook (e.g. WooCommerce order.updated). data: connection_id, provider, topic.")
	ProviderWebhookDeleted = defineAction("integrations.provider_webhook.deleted",
		"A provider webhook subscription was removed. data: connection_id, provider.")
	AIConnectionConnected = defineAction("integrations.ai_connection.connected",
		"An AI provider was added to the tenant's ordered AI connections. data: provider, model, base_url, fallback_models, label, position, enabled.")
	AIConnectionUpdated = defineAction("integrations.ai_connection.updated",
		"An AI connection's settings changed (changes: provider, model, base_url, fallback_models, label, enabled; api_key_changed when a new key was saved -- never the key).")
	AIConnectionDisconnected = defineAction("integrations.ai_connection.disconnected",
		"An AI connection was removed from the tenant's list. data: provider.")
	AIConnectionsReordered = defineAction("integrations.ai_connection.reordered",
		"The order AI features try the tenant's AI connections in changed. entity_id is the tenant. data: order (connection ids, first tried first).")
	MoneybirdImportStarted = defineAction("integrations.moneybird_import.started",
		"The owner started importing a Moneybird administration. entity_id is the import. data: steps. Never the token, the administration's name or any of its records.")
	MoneybirdImportResumed = defineAction("integrations.moneybird_import.resumed",
		"A stopped or failed Moneybird import goes on where it was. entity_id is the import. data: state, step, records, problems (counts).")
	MoneybirdImportCancelled = defineAction("integrations.moneybird_import.cancelled",
		"The owner stopped a Moneybird import; its token is forgotten. entity_id is the import. data: state, step, records, problems (counts).")
	MoneybirdImportFinished = defineAction("integrations.moneybird_import.finished",
		"A Moneybird import went through every step; its own copy of the token is forgotten (a token saved in the settings stays). entity_id is the import. data: state, step, records, problems (counts).")
	MoneybirdImportContactDecided = defineAction("integrations.moneybird_import.contact_decided",
		"The owner decided a Moneybird contact held because only its company name matched a customer or supplier here: merged into that one or added new. entity_id is the Moneybird contact id. data: kind (customer|supplier), decision (merge|create). Never the contact's name or details.")
	MoneybirdImportFailed = defineAction("integrations.moneybird_import.failed",
		"A Moneybird import stopped after failing too often or its token was refused; the token is forgotten and it can be resumed. entity_id is the import. data: state, step, records, problems (counts).")
	MoneybirdImportTokenSaved = defineAction("integrations.moneybird_import.token_saved",
		"The shop's Moneybird API token was saved, encrypted, for imports to start or resume without pasting it again. entity_id is the tenant. No data: never the token.")
	MoneybirdImportTokenRemoved = defineAction("integrations.moneybird_import.token_removed",
		"The owner removed the saved Moneybird API token. entity_id is the tenant. No data.")
)
