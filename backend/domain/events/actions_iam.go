package events

// IAM actions (backend/application/iam). Pairing codes and tokens are
// secrets and never appear in events.
var (
	GroupCreated = defineAction("iam.group.created",
		"A permission group was created. data: name, description.")
	GroupUpdated = defineAction("iam.group.updated",
		"A permission group changed (changes: name, description).")
	GroupDeleted = defineAction("iam.group.deleted",
		"A permission group was deleted. data: name.")
	GroupMemberAdded = defineAction("iam.group_member.added",
		"A user joined a permission group. entity_id is the group. data: user_id.")
	GroupMemberRemoved = defineAction("iam.group_member.removed",
		"A user left a permission group. entity_id is the group. data: user_id.")
	GroupPermissionAssigned = defineAction("iam.group_permission.assigned",
		"A permission rule was granted to a group (re-granting an existing rule raises nothing). entity_id is the group. data: rule; replaces: the old rule, when a migration copied a grant to a renamed rule (actor system).")
	GroupPermissionRevoked = defineAction("iam.group_permission.revoked",
		"A permission rule was taken from a group. entity_id is the group. data: rule.")
	ScannerPairingCodeCreated = defineAction("iam.scanner_pairing_code.created",
		"A user asked to pair a scanner device. data: user_id, role, expires_at.")
	ScannerPairingCodeClaimed = defineAction("iam.scanner_pairing_code.claimed",
		"A scanner device claimed a pairing code and got a session acting as the pairing user (the actor). data: user_id, role.")
	DeviceAuthorizationCreated = defineAction("iam.device_authorization.created",
		"A signed-in user let a phone connect: a one-time code for the app was made. data: device_name, role (the phone's: a super admin's phone is the shop's customer_owner), expires_at.")
	DeviceAuthorized = defineAction("iam.device.authorized",
		"A phone traded its one-time code for a device login and acts as the user who connected it (the actor). data: user_id, name, role.")
	DeviceRevoked = defineAction("iam.device.revoked",
		"A phone's login was revoked: its sessions stop at once (changes: revoked_at). data: user_id, name, reason (inactive when the system revoked a phone unused for too long; absent when a person revoked it).")
)
