package messagecenter

import mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"

// ListTriggers is every event a rule can fire on, then the emails the
// invoices send themselves (SentWith set, #409), with the variables their
// templates can use -- the catalog the template editor shows. Static, no
// tenant data.
func ListTriggers() []mcDomain.Trigger {
	return append(append([]mcDomain.Trigger{}, mcDomain.Triggers...), mcDomain.SelfSentTriggers...)
}
