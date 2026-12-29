package messagecenter

import "github.com/adirkuhn/commerceos/domain/messaging"

// MessageDocuments are what an event's message goes out with besides its
// template's words (#342: a refund's issued credit note): values for the
// template (Data, e.g. credit_note_number) and files for its email.
type MessageDocuments struct {
	Data        map[string]any
	Attachments []messaging.Attachment
}
