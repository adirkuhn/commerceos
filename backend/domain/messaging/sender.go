package messaging

import (
	"net/mail"
	"strings"
)

// SenderHeaders is the From and Reply-To an email goes out with through a
// connection sending as connFrom. The message's FromAddress is used as is
// only on the connection's own domain, since a mail server signs for its
// domain alone; any other address is sent from the connection's address
// and answers go to it by Reply-To. FromName is shown on either.
func SenderHeaders(connFrom string, msg Message) (from, replyTo string) {
	replyTo = strings.TrimSpace(msg.ReplyTo)
	want := strings.TrimSpace(msg.FromAddress)
	conn, err := mail.ParseAddress(connFrom)
	if err != nil {
		if replyTo == "" {
			replyTo = want
		}
		return connFrom, replyTo
	}
	address := conn.Address
	if want != "" {
		if strings.EqualFold(domainOf(want), domainOf(conn.Address)) {
			address = want
		} else if replyTo == "" {
			replyTo = want
		}
	}
	name := strings.TrimSpace(msg.FromName)
	if name == "" && address == conn.Address {
		name = conn.Name
	}
	if name == "" {
		return address, replyTo
	}
	return (&mail.Address{Name: name, Address: address}).String(), replyTo
}

func domainOf(address string) string {
	return address[strings.LastIndex(address, "@")+1:]
}
