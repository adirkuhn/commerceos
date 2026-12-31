package documents

import (
	"context"
	"maps"
	"strings"

	"github.com/adirkuhn/commerceos/domain/documents"
	"github.com/adirkuhn/commerceos/domain/locale"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/domain/messaging"
)

// linkPlaceholder stands for the online quote's link in the send form:
// the link is made when the email goes out.
const linkPlaceholder = "{link}"

// quoteOrderKey is the Message Center email a quote or an order
// confirmation goes with (#409): an order's, a quote's, or a quote's to
// answer online.
func quoteOrderKey(source mcDomain.SentEmailSource, online bool) string {
	switch {
	case source == mcDomain.SentEmailSourceOrder:
		return mcDomain.DefaultOrderDocument
	case online:
		return mcDomain.DefaultQuoteOnline
	}
	return mcDomain.DefaultQuote
}

// quoteOrderEmail is document d's email key in its language, link (when
// online) filled in.
func (s *Service) quoteOrderEmail(ctx context.Context, key string, d documents.Document, link string) (*mcDomain.DocumentEmail, error) {
	values := documents.EmailValues(d)
	if key == mcDomain.DefaultQuoteOnline {
		values = maps.Clone(values)
		values["link"] = link
	}
	return s.d.Emails.Template(ctx, key, locale.Locale(d.Language), values)
}

// quoteOrderMessage is the email a quote or an order confirmation goes out
// as: the Message Center template in the shop's look when subject and
// body still say what it says (templated), else what they say, written in
// the shop's frame with the link filled in. Without Emails, msg as is.
func (s *Service) quoteOrderMessage(ctx context.Context, source mcDomain.SentEmailSource, d documents.Document, msg messaging.Message, subject, body, link string) (_ messaging.Message, templated bool, err error) {
	if s.d.Emails == nil {
		return msg, false, nil
	}
	key := quoteOrderKey(source, link != "")
	offered, err := s.quoteOrderEmail(ctx, key, d, linkPlaceholder)
	if err != nil {
		return msg, false, err
	}
	var e *mcDomain.DocumentEmail
	templated = strings.TrimSpace(offered.Subject) == strings.TrimSpace(subject) && strings.TrimSpace(offered.Text) == strings.TrimSpace(body)
	if templated {
		e, err = s.quoteOrderEmail(ctx, key, d, link)
	} else {
		e, err = s.d.Emails.Written(ctx, subject, strings.ReplaceAll(body, linkPlaceholder, link))
	}
	if err != nil {
		return msg, false, err
	}
	msg.Subject, msg.HTMLBody, msg.Body = e.Subject, e.HTML, e.Text
	return msg, templated, nil
}

// signedQuoteMessage is the signed quote's email: its template, greeting
// no one by name (it goes to the shop too), or as before without Emails.
func (s *Service) signedQuoteMessage(ctx context.Context, d documents.Document) (subject, body, html string, err error) {
	if s.d.Emails == nil {
		subject, body = documents.SignedQuoteEmail(d)
		return subject, body, "", nil
	}
	values := maps.Clone(documents.EmailValues(d))
	values["customer_first_name"] = ""
	e, err := s.d.Emails.Template(ctx, mcDomain.DefaultQuoteSigned, locale.Locale(d.Language), values)
	if err != nil {
		return "", "", "", err
	}
	return e.Subject, e.Text, e.HTML, nil
}
