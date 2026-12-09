package scheduler_test

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"

	appdocuments "github.com/adirkuhn/commerceos/application/documents"
	"github.com/adirkuhn/commerceos/application/scheduler"
	"github.com/adirkuhn/commerceos/domain/docsend"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

type stubDocumentSender struct {
	due     map[appdocuments.SendKind][]docsend.Due
	failDue appdocuments.SendKind
	fail    string
	sent    []string
}

func (s *stubDocumentSender) DueDocumentSends(_ context.Context, kind appdocuments.SendKind) ([]docsend.Due, error) {
	if kind == s.failDue {
		return nil, errors.New("db down")
	}
	return s.due[kind], nil
}

func (s *stubDocumentSender) SendPlannedDocument(ctx context.Context, kind appdocuments.SendKind, id, sendID string) error {
	s.sent = append(s.sent, string(kind)+":"+tenant.IDFromContext(ctx)+"/"+id+"/"+sendID)
	if sendID == s.fail {
		return errors.New("mail server")
	}
	return nil
}

func TestRunDocumentScheduledSends_sendsEachAsItsShop(t *testing.T) {
	docs := &stubDocumentSender{fail: "s-1", due: map[appdocuments.SendKind][]docsend.Due{
		appdocuments.SendQuote: {{TenantID: "t-1", DocumentID: "q-1", SendID: "s-1"}, {TenantID: "t-2", DocumentID: "q-2", SendID: "s-2"}},
	}}

	assert.NoError(t, scheduler.NewRunDocumentScheduledSendsUseCase(docs, appdocuments.SendQuote).Run(context.Background()))

	assert.Equal(t, []string{"quote:t-1/q-1/s-1", "quote:t-2/q-2/s-2"}, docs.sent, "one failing does not stop the rest")
}

func TestRunDocumentScheduledSends_aKindFailingDoesNotStopTheOthers(t *testing.T) {
	docs := &stubDocumentSender{failDue: "broken", due: map[appdocuments.SendKind][]docsend.Due{
		appdocuments.SendQuote: {{TenantID: "t-1", DocumentID: "q-1", SendID: "s-1"}},
	}}

	err := scheduler.NewRunDocumentScheduledSendsUseCase(docs, "broken", appdocuments.SendQuote).Run(context.Background())

	assert.ErrorContains(t, err, "db down")
	assert.Equal(t, []string{"quote:t-1/q-1/s-1"}, docs.sent)
}
