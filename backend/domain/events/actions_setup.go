package events

// The first-run set-up checklist (backend/application/setup). Only counts:
// never what the shop filled in.
var (
	SetupChecklistDismissed = defineAction("settings.setup_checklist.dismissed",
		"An owner or admin hid the shop's set-up checklist; entity_id is the tenant (data: done, total).")
	SetupChecklistRestored = defineAction("settings.setup_checklist.restored",
		"An owner or admin brought the shop's set-up checklist back; entity_id is the tenant (data: done, total).")
	ModulesConfirmed = defineAction("settings.modules.confirmed",
		"An owner or admin confirmed the shop's modules as they are from the set-up checklist, saving each one's state as the shop's choice; entity_id is the tenant (data: enabled, the number of modules on).")
)
