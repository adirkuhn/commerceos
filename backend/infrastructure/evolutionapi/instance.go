package evolutionapi

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/adirkuhn/commerceos/domain/integrations"
	"github.com/adirkuhn/commerceos/internal/netguard"
)

// readTimeout bounds one state read: a gateway that does not answer must
// not hold Integrations ▸ WhatsApp (#368).
const readTimeout = 5 * time.Second

// maxReadBody bounds a state answer (the admin list holds every instance).
const maxReadBody = 1 << 20

// instanceReader reads one instance's state from Evolution GO:
//   - GET /instance/status with the instance's own key (apikey header):
//     {"message":"success","data":{"Connected":bool,"LoggedIn":bool,"Name":string}}
//     -- no json tags upstream, hence the capitalised keys; no number.
//   - GET /instance/all with the gateway's global key: every instance with
//     its jid, connected (= logged in) and disconnect_reason -- and its
//     token, so the body never leaves this function.
//
// Both refuse a wrong key with 401 {"error":"not authorized"}. Shapes from
// evolution-go's pkg/routes/routes.go, pkg/middleware/auth_middleware.go,
// pkg/instance/{handler,service,model}.
type instanceReader struct {
	baseURL, instanceName, apiKey, adminKey string
	http                                    *http.Client
}

var _ integrations.EvolutionInstanceReader = (*instanceReader)(nil)

// NewInstanceReader implements integrations.EvolutionInstanceReaderFactory.
func (ClientFactory) NewInstanceReader(baseURL, instanceName, apiKey, adminKey string) (integrations.EvolutionInstanceReader, error) {
	return &instanceReader{
		baseURL: strings.TrimRight(baseURL, "/"), instanceName: instanceName, apiKey: apiKey, adminKey: adminKey,
		http: netguard.Default().Client(readTimeout),
	}, nil
}

func (r *instanceReader) Status(ctx context.Context) (integrations.EvolutionStatus, error) {
	var body struct {
		Data struct {
			Connected bool `json:"Connected"`
			LoggedIn  bool `json:"LoggedIn"`
		} `json:"data"`
	}
	if err := r.get(ctx, "/instance/status", r.apiKey, &body); err != nil {
		return integrations.EvolutionStatus{}, fmt.Errorf("evolutionapi: status: %w", err)
	}
	return integrations.EvolutionStatus{Connected: body.Data.Connected, LoggedIn: body.Data.LoggedIn}, nil
}

func (r *instanceReader) Instance(ctx context.Context) (*integrations.EvolutionInstance, error) {
	if r.adminKey == "" {
		return nil, nil
	}
	var body struct {
		Data []struct {
			Name             string `json:"name"`
			Jid              string `json:"jid"`
			Connected        bool   `json:"connected"`
			DisconnectReason string `json:"disconnect_reason"`
		} `json:"data"`
	}
	if err := r.get(ctx, "/instance/all", r.adminKey, &body); err != nil {
		return nil, fmt.Errorf("evolutionapi: instances: %w", err)
	}
	for _, in := range body.Data {
		if in.Name == r.instanceName {
			return &integrations.EvolutionInstance{Name: in.Name, Jid: in.Jid, LoggedIn: in.Connected, DisconnectReason: in.DisconnectReason}, nil
		}
	}
	return nil, nil
}

// get never puts the body in an error: the admin list carries tokens.
func (r *instanceReader) get(ctx context.Context, path, key string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.baseURL+path, nil)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	req.Header.Set(apiKeyHeader, key)
	resp, err := r.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return integrations.ErrEvolutionUnauthorized
	case resp.StatusCode < 200 || resp.StatusCode >= 300:
		return fmt.Errorf("status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxReadBody)).Decode(out); err != nil {
		return fmt.Errorf("decode answer: %w", err)
	}
	return nil
}
