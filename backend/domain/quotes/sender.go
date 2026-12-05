package quotes

import "github.com/adirkuhn/commerceos/domain/senders"

// SetSender picks the sender identity a draft goes out as; nil follows
// its workflow's. A final quote keeps the one it was made final with.
func (q *Quote) SetSender(id *string) error {
	if !q.IsDraft() {
		return senders.ErrFixed
	}
	if id != nil && *id == "" {
		id = nil
	}
	q.SenderIdentityID = id
	return nil
}

// FixSender keeps the sender identity the quote is made final with: its
// own pick, else its workflow's (workflowSender). Call it before Finalise.
func (q *Quote) FixSender(workflowSender *string) {
	q.SenderIdentityID = senders.Resolve(q.SenderIdentityID, !q.IsDraft(), workflowSender)
}
