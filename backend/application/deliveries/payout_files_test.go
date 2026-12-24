package deliveries_test

import (
	"bytes"
	"context"
	"errors"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/adirkuhn/commerceos/application/deliveries"
	"github.com/adirkuhn/commerceos/application/eventrecord/eventrecordtest"
	deliveriesDomain "github.com/adirkuhn/commerceos/domain/deliveries"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

var pdfBytes = []byte("%PDF-1.4\n1 0 obj\n<<>>\nendobj\n")

type fakeStorage struct {
	saved   map[string][]byte
	deleted []string
}

func (f *fakeStorage) Save(_ context.Context, tenantID, name string, r io.Reader) (string, error) {
	b, err := io.ReadAll(r)
	if err != nil {
		return "", err
	}
	url := "https://files/" + tenantID + "/" + name
	f.saved[url] = b
	return url, nil
}

func (f *fakeStorage) Get(_ context.Context, url string) (io.ReadCloser, error) {
	b, ok := f.saved[url]
	if !ok {
		return nil, errors.New("no such file")
	}
	return io.NopCloser(bytes.NewReader(b)), nil
}

func (f *fakeStorage) Delete(_ context.Context, url string) error {
	f.deleted = append(f.deleted, url)
	return nil
}

type fakePayoutFiles struct {
	byID    map[string]*deliveriesDomain.PayoutFile
	added   *deliveriesDomain.PayoutFile
	removed string
	addErr  error
}

func (f *fakePayoutFiles) AddFile(_ context.Context, file *deliveriesDomain.PayoutFile) error {
	if f.addErr != nil {
		return f.addErr
	}
	file.ID = "f-new"
	f.added = file
	return nil
}

func (f *fakePayoutFiles) GetFile(_ context.Context, payoutID, fileID string) (*deliveriesDomain.PayoutFile, error) {
	file, ok := f.byID[fileID]
	if !ok || file.PayoutID != payoutID {
		return nil, deliveriesDomain.ErrPayoutFileNotFound
	}
	return file, nil
}

func (f *fakePayoutFiles) RemoveFile(_ context.Context, _, fileID string) error {
	f.removed = fileID
	return nil
}

type filesSetup struct {
	payouts *fakePayoutRepo
	files   *fakePayoutFiles
	storage *fakeStorage
	outbox  *eventrecordtest.Outbox
	uc      *deliveries.PayoutFilesUseCase
}

func newFiles(t *testing.T, txs int, status deliveriesDomain.PayoutStatus) filesSetup {
	s := filesSetup{
		payouts: newFakePayoutRepo(nil),
		files:   &fakePayoutFiles{byID: map[string]*deliveriesDomain.PayoutFile{}},
		storage: &fakeStorage{saved: map[string][]byte{}},
		outbox:  &eventrecordtest.Outbox{},
	}
	s.payouts.stored["p-1"] = &deliveriesDomain.Payout{ID: "p-1", TenantID: "tenant-1", Status: status}
	s.uc = deliveries.NewPayoutFilesUseCase(newMockGormDB(t, txs), s.payouts, s.files, s.storage, s.outbox, clock)
	return s
}

func TestAddFile_KeepsTheProofWithThePayment(t *testing.T) {
	s := newFiles(t, 2, deliveriesDomain.PayoutPaid)

	f, err := s.uc.AddFile(ctxAs(tenant.RoleCustomerAdmin), "p-1", deliveries.FileUpload{Name: "transfer.pdf", Data: pdfBytes})

	require.NoError(t, err)
	assert.Equal(t, "f-new", f.ID)
	assert.Equal(t, "application/pdf", f.ContentType)
	assert.Equal(t, int64(len(pdfBytes)), f.SizeBytes)
	assert.Equal(t, "https://files/tenant-1/transfer.pdf", f.URL)
	assert.True(t, bytes.Equal(pdfBytes, s.storage.saved[f.URL]))
	e, err := s.outbox.Only()
	require.NoError(t, err)
	assert.Equal(t, "deliveries.payout.file_added", e.Subject)
	assert.Equal(t, "f-new", e.Changes()["file_id"][1])
}

func TestAddFile_Refuses(t *testing.T) {
	cases := map[string]struct {
		role   tenant.Role
		status deliveriesDomain.PayoutStatus
		data   []byte
		want   error
	}{
		"not an admin":   {tenant.RoleCustomerUser, deliveriesDomain.PayoutPaid, pdfBytes, deliveriesDomain.ErrCourierForbidden},
		"not a pdf":      {tenant.RoleCustomerAdmin, deliveriesDomain.PayoutPaid, []byte("<html></html>"), deliveriesDomain.ErrPayoutFileType},
		"voided payment": {tenant.RoleCustomerAdmin, deliveriesDomain.PayoutVoided, pdfBytes, deliveriesDomain.ErrPayoutAlreadyVoided},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			s := newFiles(t, 2, tc.status)

			_, err := s.uc.AddFile(ctxAs(tc.role), "p-1", deliveries.FileUpload{Name: "x.pdf", Data: tc.data})

			assert.True(t, errors.Is(err, tc.want), "got %v", err)
			assert.Nil(t, s.files.added)
			assert.Empty(t, s.storage.saved)
			assert.Empty(t, s.outbox.Events)
		})
	}
}

func TestAddFile_DropsTheStoredFileWhenSavingTheRecordFails(t *testing.T) {
	s := newFiles(t, 2, deliveriesDomain.PayoutOpen)
	s.files.addErr = errors.New("db down")

	_, err := s.uc.AddFile(ctxAs(tenant.RoleCustomerAdmin), "p-1", deliveries.FileUpload{Name: "x.pdf", Data: pdfBytes})

	require.Error(t, err)
	assert.Equal(t, []string{"https://files/tenant-1/x.pdf"}, s.storage.deleted)
}

func TestRemoveFile_DeletesTheRecordThenTheStoredFile(t *testing.T) {
	s := newFiles(t, 1, deliveriesDomain.PayoutPaid)
	s.files.byID["f-1"] = &deliveriesDomain.PayoutFile{ID: "f-1", PayoutID: "p-1", FileName: "x.pdf", URL: "https://files/x.pdf"}

	require.NoError(t, s.uc.RemoveFile(ctxAs(tenant.RoleCustomerAdmin), "p-1", "f-1"))

	assert.Equal(t, "f-1", s.files.removed)
	assert.Equal(t, []string{"https://files/x.pdf"}, s.storage.deleted)
	assert.Equal(t, []string{"deliveries.payout.file_removed"}, s.outbox.Subjects())
}

func TestRemoveFile_Refuses(t *testing.T) {
	s := newFiles(t, 1, deliveriesDomain.PayoutPaid)

	err := s.uc.RemoveFile(ctxAs(tenant.RoleCustomerAdmin), "p-1", "f-x")
	assert.True(t, errors.Is(err, deliveriesDomain.ErrPayoutFileNotFound))
	err = s.uc.RemoveFile(ctxAs(tenant.RoleCustomerUser), "p-1", "f-x")
	assert.True(t, errors.Is(err, deliveriesDomain.ErrCourierForbidden))
	assert.Empty(t, s.storage.deleted)
}

func TestOpenFile_ReadsTheProofBack(t *testing.T) {
	s := newFiles(t, 1, deliveriesDomain.PayoutPaid)
	s.files.byID["f-1"] = &deliveriesDomain.PayoutFile{ID: "f-1", PayoutID: "p-1", FileName: "transfer.pdf", ContentType: "application/pdf", URL: "private:tenant-1/a.pdf"}
	s.storage.saved["private:tenant-1/a.pdf"] = pdfBytes

	f, err := s.uc.OpenFile(ctxAs(tenant.RoleCustomerUser), "p-1", "f-1")

	require.NoError(t, err)
	assert.Equal(t, "transfer.pdf", f.Name)
	assert.Equal(t, "application/pdf", f.ContentType)
	assert.Equal(t, pdfBytes, f.Data)
}

func TestOpenFile_UnknownFile(t *testing.T) {
	s := newFiles(t, 1, deliveriesDomain.PayoutPaid)
	s.files.byID["f-1"] = &deliveriesDomain.PayoutFile{ID: "f-1", PayoutID: "p-other", URL: "private:x"}

	_, err := s.uc.OpenFile(ctxAs(tenant.RoleCustomerAdmin), "p-1", "f-1")

	assert.ErrorIs(t, err, deliveriesDomain.ErrPayoutFileNotFound)
}

func TestOpenFile_StoredFileGone(t *testing.T) {
	s := newFiles(t, 1, deliveriesDomain.PayoutPaid)
	s.files.byID["f-1"] = &deliveriesDomain.PayoutFile{ID: "f-1", PayoutID: "p-1", URL: "private:gone"}

	_, err := s.uc.OpenFile(ctxAs(tenant.RoleCustomerAdmin), "p-1", "f-1")

	require.Error(t, err)
	assert.NotErrorIs(t, err, deliveriesDomain.ErrPayoutFileNotFound)
}
