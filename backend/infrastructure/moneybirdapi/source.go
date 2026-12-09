package moneybirdapi

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	appmb "github.com/adirkuhn/commerceos/application/mbimport"
	"github.com/adirkuhn/commerceos/domain/mbimport"
)

// Source opens readers on Moneybird's API for the importer
// (application/mbimport.Source).
type Source struct {
	// BaseURL is DefaultBaseURL when empty; tests point it at a stand-in.
	BaseURL string
	HTTP    *http.Client
	// Limit and Window are the client's rate limit; Moneybird's when zero.
	Limit  int
	Window time.Duration
}

// clients keeps one client per base URL and token for the life of the
// process, so its rate limit counts the requests of every run of an
// import, not of each run alone: runs follow each other within seconds.
var clients sync.Map

// Open implements application/mbimport.Source.
func (s Source) Open(token string) appmb.Reader {
	sum := sha256.Sum256([]byte(token))
	key := s.BaseURL + "|" + hex.EncodeToString(sum[:])
	c, _ := clients.LoadOrStore(key, &Client{BaseURL: s.BaseURL, Token: token, HTTP: s.HTTP, Limit: s.Limit, Window: s.Window})
	return reader{c: c.(*Client)}
}

type reader struct{ c *Client }

// importError tells the importer Moneybird refused the token (which stops
// the import) or has no such record; other errors are tried again later.
func importError(err error) error {
	switch {
	case errors.Is(err, ErrTokenRejected):
		return mbimport.ErrTokenRejected
	case errors.Is(err, ErrNotFound):
		return mbimport.ErrNotInMoneybird
	}
	return err
}

func (r reader) Administrations(ctx context.Context) ([]mbimport.Administration, error) {
	list, err := r.c.Administrations(ctx)
	if err != nil {
		return nil, importError(err)
	}
	out := make([]mbimport.Administration, len(list))
	for i, a := range list {
		out[i] = mbimport.Administration{ID: a.ID, Name: a.Name, Country: a.Country, Currency: a.Currency}
	}
	return out, nil
}

func (r reader) List(ctx context.Context, adminID, path string) ([]json.RawMessage, error) {
	out, err := r.c.List(ctx, adminID, path, nil)
	return out, importError(err)
}

func (r reader) Get(ctx context.Context, adminID, path string) (json.RawMessage, error) {
	out, err := r.c.Get(ctx, adminID, path, nil)
	return out, importError(err)
}

func (r reader) SyncIDs(ctx context.Context, adminID, kind string) ([]mbimport.Version, error) {
	return r.syncIDs(ctx, adminID, kind, nil)
}

// SyncIDsIn lists the records of a kind in period ("201801..202712").
func (r reader) SyncIDsIn(ctx context.Context, adminID, kind, period string) ([]mbimport.Version, error) {
	return r.syncIDs(ctx, adminID, kind, url.Values{"filter": {"period:" + period}})
}

func (r reader) syncIDs(ctx context.Context, adminID, kind string, query url.Values) ([]mbimport.Version, error) {
	list, err := r.c.SyncIDs(ctx, adminID, kind, query)
	if err != nil {
		return nil, importError(err)
	}
	out := make([]mbimport.Version, len(list))
	for i, v := range list {
		out[i] = mbimport.Version{ID: mbimport.ID(v.ID), Version: v.Version}
	}
	return out, nil
}

func (r reader) FetchByIDs(ctx context.Context, adminID, kind string, ids []mbimport.ID) ([]json.RawMessage, error) {
	plain := make([]string, len(ids))
	for i, id := range ids {
		plain[i] = string(id)
	}
	out, err := r.c.FetchByIDs(ctx, adminID, kind, plain)
	return out, importError(err)
}

// maxFile is the largest file an import downloads; a little over the
// 10 MB the shop keeps, so a file too large is told from a cut one.
const maxFile = 11 << 20

// Download reads a file in the administration. A file Moneybird no longer
// has, or one too large to keep, reads as mbimport.ErrNotInMoneybird: the
// record comes in without it.
func (r reader) Download(ctx context.Context, adminID, path string) ([]byte, string, error) {
	url := strings.TrimRight(r.c.base().String(), "/") + "/" + adminID + "/" + strings.TrimLeft(path, "/")
	data, contentType, err := r.c.Download(ctx, url, maxFile)
	var status *StatusError
	if errors.Is(err, ErrTooLarge) || errors.Is(err, ErrNotFound) || (errors.As(err, &status) && status.Status < 500) {
		return nil, "", mbimport.ErrNotInMoneybird
	}
	return data, contentType, importError(err)
}
