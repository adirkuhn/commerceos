package events

// Sender identities (backend/application/senders). Their details are the
// shop's business data and stay out of events: only ids and which fields
// changed.
var (
	SenderIdentityCreated = defineAction("settings.sender_identity.created",
		"A sender identity (a trading name the shop's documents can go out as) was added. data: has_logo, has_own_bank_account.")
	SenderIdentityUpdated = defineAction("settings.sender_identity.updated",
		"A sender identity's details were changed. data: changed_fields (trading_name, legal_name, vat_number, chamber_of_commerce, address, email, reply_to, phone, website, bank_account, logo).")
	SenderIdentityArchived = defineAction("settings.sender_identity.archived",
		"A sender identity was archived: nothing new picks it; documents and workflows that did keep it.")
	SenderIdentityRestored = defineAction("settings.sender_identity.restored",
		"An archived sender identity was brought back.")
)
