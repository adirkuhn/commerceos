package messagecenter

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"

	"gorm.io/gorm"

	"github.com/adirkuhn/commerceos/application/eventrecord"
	"github.com/adirkuhn/commerceos/domain/events"
	mcDomain "github.com/adirkuhn/commerceos/domain/messagecenter"
	"github.com/adirkuhn/commerceos/internal/idgen"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// maxLogoBytes keeps a logo small enough for every inbox.
const maxLogoBytes = 1 << 20

// logoExtensions are the logo types every mail program shows (#387): no
// WebP, no SVG.
var logoExtensions = map[string]string{"image/png": "png", "image/jpeg": "jpg"}

// EmailLookUpdate is a change to the look: the main colour ("" not set)
// and whether to take the logo away. The logo itself only comes through
// UploadLogo.
type EmailLookUpdate struct {
	Color      string
	RemoveLogo bool
}

// EmailLookUseCase reads and changes a shop's look in the built-in
// customer emails (#387). It never writes a template: the templates read
// the look when a message is written, so they keep counting as unedited.
type EmailLookUseCase struct {
	db      *gorm.DB
	repo    mcDomain.EmailLookRepository
	storage imageStorage
	outbox  eventrecord.Enqueuer
}

func NewEmailLookUseCase(db *gorm.DB, repo mcDomain.EmailLookRepository, storage imageStorage, outbox eventrecord.Enqueuer) *EmailLookUseCase {
	return &EmailLookUseCase{db: db, repo: repo, storage: storage, outbox: outbox}
}

func (uc *EmailLookUseCase) Get(ctx context.Context) (mcDomain.EmailLook, error) {
	var out mcDomain.EmailLook
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		var err error
		out, err = uc.repo.Get(ctx)
		return err
	})
	if err != nil {
		return mcDomain.EmailLook{}, fmt.Errorf("getEmailLook: %w", err)
	}
	return out, nil
}

func (uc *EmailLookUseCase) Update(ctx context.Context, in EmailLookUpdate) (mcDomain.EmailLook, error) {
	color, err := mcDomain.NormalizeBrandColor(in.Color)
	if err != nil {
		return mcDomain.EmailLook{}, fmt.Errorf("updateEmailLook: %w", err)
	}
	out, err := uc.change(ctx, func(l *mcDomain.EmailLook) {
		l.Color = color
		if in.RemoveLogo {
			l.LogoURL = ""
		}
	})
	if err != nil {
		return mcDomain.EmailLook{}, fmt.Errorf("updateEmailLook: %w", err)
	}
	return out, nil
}

// UploadLogo stores a PNG or JPG (told by its bytes, never its name) and
// makes it the shop's logo.
func (uc *EmailLookUseCase) UploadLogo(ctx context.Context, file io.Reader) (mcDomain.EmailLook, error) {
	data, err := io.ReadAll(io.LimitReader(file, maxLogoBytes+1))
	if err != nil {
		return mcDomain.EmailLook{}, fmt.Errorf("uploadEmailLogo: %w", err)
	}
	if len(data) > maxLogoBytes {
		return mcDomain.EmailLook{}, fmt.Errorf("uploadEmailLogo: %w", mcDomain.ErrLogoTooLarge)
	}
	ext, ok := logoExtensions[http.DetectContentType(data)]
	if !ok {
		return mcDomain.EmailLook{}, fmt.Errorf("uploadEmailLogo: %w", mcDomain.ErrLogoTypeUnsupported)
	}
	url, err := uc.storage.Save(ctx, tenant.IDFromContext(ctx), "message-images/logo-"+idgen.NewV4()+"."+ext, bytes.NewReader(data))
	if err != nil {
		return mcDomain.EmailLook{}, fmt.Errorf("uploadEmailLogo: %w", err)
	}
	out, err := uc.change(ctx, func(l *mcDomain.EmailLook) { l.LogoURL = url })
	if err != nil {
		return mcDomain.EmailLook{}, fmt.Errorf("uploadEmailLogo: %w", err)
	}
	return out, nil
}

// change applies edit to the saved look and, when that changes it, saves
// and records it.
func (uc *EmailLookUseCase) change(ctx context.Context, edit func(*mcDomain.EmailLook)) (mcDomain.EmailLook, error) {
	var out mcDomain.EmailLook
	err := tenant.WithTenant(ctx, uc.db, func(ctx context.Context) error {
		before, err := uc.repo.Get(ctx)
		if err != nil {
			return err
		}
		out = before
		out.TenantID = tenant.IDFromContext(ctx)
		edit(&out)
		if out.Color == before.Color && out.LogoURL == before.LogoURL {
			return nil
		}
		if err := uc.repo.Save(ctx, out); err != nil {
			return err
		}
		return eventrecord.Record(ctx, uc.outbox, events.EmailLookUpdated, out.TenantID, eventrecord.NewChanges().
			Set("color", before.Color, out.Color).Set("logo_url", before.LogoURL, out.LogoURL))
	})
	return out, err
}
