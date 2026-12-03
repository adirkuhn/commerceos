// Package emailin serves the API of the shop's mailbox for incoming
// documents (api/emailin).
package emailin

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	genemailin "github.com/adirkuhn/commerceos/api/emailin"
	"github.com/adirkuhn/commerceos/application/eventrecord"
	appemailin "github.com/adirkuhn/commerceos/application/emailin"
	"github.com/adirkuhn/commerceos/domain/emailin"
	"github.com/adirkuhn/commerceos/domain/errs"
	"github.com/adirkuhn/commerceos/infrastructure/middleware"
	"github.com/adirkuhn/commerceos/infrastructure/repositories"
)

type service interface {
	Get(ctx context.Context) (*emailin.Mailbox, error)
	Save(ctx context.Context, in emailin.Input) (*emailin.Mailbox, error)
	Delete(ctx context.Context) error
	Test(ctx context.Context, in emailin.Input) error
}

type Handler struct{ svc service }

func NewHandler(svc service) *Handler { return &Handler{svc: svc} }

// Register mounts the API on rg.
func Register(rg gin.IRouter, db *gorm.DB, outbox eventrecord.Enqueuer, dialer emailin.Dialer, secret string) {
	svc := appemailin.NewService(db, repositories.NewIncomingMailboxRepo(db), dialer, secret, outbox)
	genemailin.RegisterHandlers(rg, NewHandler(svc))
}

func (h *Handler) GetIncomingMailbox(c *gin.Context) {
	m, err := h.svc.Get(c.Request.Context())
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genemailin.MailboxResponse{Data: toAPI(*m)})
}

func (h *Handler) SaveIncomingMailbox(c *gin.Context) {
	var body genemailin.MailboxInput
	if err := c.ShouldBindJSON(&body); err != nil {
		middleware.Fail(c, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	m, err := h.svc.Save(c.Request.Context(), fromAPI(body))
	if err != nil {
		fail(c, err)
		return
	}
	c.JSON(http.StatusOK, genemailin.MailboxResponse{Data: toAPI(*m)})
}

func (h *Handler) DeleteIncomingMailbox(c *gin.Context) {
	if err := h.svc.Delete(c.Request.Context()); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *Handler) TestIncomingMailbox(c *gin.Context) {
	var body genemailin.MailboxInput
	if err := c.ShouldBindJSON(&body); err != nil {
		middleware.Fail(c, http.StatusBadRequest, "VALIDATION_ERROR", err.Error())
		return
	}
	if err := h.svc.Test(c.Request.Context(), fromAPI(body)); err != nil {
		fail(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func fromAPI(b genemailin.MailboxInput) emailin.Input {
	in := emailin.Input{Enabled: b.Enabled, Host: b.Host, Port: b.Port, Security: emailin.Security(b.Security), Username: b.Username, Password: b.Password}
	if b.Folder != nil {
		in.Folder = *b.Folder
	}
	if b.ProcessedFolder != nil {
		in.ProcessedFolder = *b.ProcessedFolder
	}
	return in
}

func toAPI(m emailin.Mailbox) genemailin.Mailbox {
	return genemailin.Mailbox{
		Enabled: m.Enabled, Host: m.Host, Port: m.Port, Security: genemailin.Security(m.Security), Username: m.Username,
		HasPassword: m.PasswordEncrypted != "", Folder: m.Folder, ProcessedFolder: m.ProcessedFolder, Failures: m.Failures,
		NextAttemptAt: utc(m.NextAttemptAt), LastCheckedAt: utc(m.LastCheckedAt), LastErrorCode: m.LastErrorCode,
	}
}

func utc(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func fail(c *gin.Context, err error) {
	var coded *errs.Coded
	switch {
	case errors.Is(err, emailin.ErrNotFound):
		middleware.FailErr(c, http.StatusNotFound, "NOT_FOUND", err)
	case errors.Is(err, emailin.ErrForbidden):
		middleware.FailErr(c, http.StatusForbidden, "FORBIDDEN", err)
	case errors.As(err, &coded):
		middleware.FailErr(c, http.StatusUnprocessableEntity, "VALIDATION_ERROR", err)
	default:
		middleware.FailErr(c, http.StatusInternalServerError, "INTERNAL_ERROR", err)
	}
}
