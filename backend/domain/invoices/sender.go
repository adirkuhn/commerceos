package invoices

import "github.com/adirkuhn/commerceos/domain/senders"

// SenderFixed: the invoice no longer follows its workflow's sender
// identity. An issued invoice keeps the one it went out with; a credit
// note goes out as the invoice it credits did.
func (i Invoice) SenderFixed() bool { return i.Status == Issued || i.IsCreditNote() }

// SetSender picks the sender identity a draft goes out as; nil follows
// its workflow's (a credit note's: the company profile).
func (i *Invoice) SetSender(id *string) error {
	if i.Status == Issued {
		return senders.ErrFixed
	}
	if id != nil && *id == "" {
		id = nil
	}
	i.SenderIdentityID = id
	return nil
}

// FixSender keeps the sender identity the invoice is issued with: its
// own pick, else its workflow's (workflowSender).
func (i *Invoice) FixSender(workflowSender *string) {
	i.SenderIdentityID = senders.Resolve(i.SenderIdentityID, i.SenderFixed(), workflowSender)
}
