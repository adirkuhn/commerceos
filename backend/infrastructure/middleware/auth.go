package middleware

import (
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"

	"github.com/adirkuhn/commerceos/internal/tenant"
)

type Role = tenant.Role

const (
	RoleSuperAdmin    = tenant.RoleSuperAdmin
	RoleCustomerOwner = tenant.RoleCustomerOwner
	RoleCustomerAdmin = tenant.RoleCustomerAdmin
	RoleCustomerUser  = tenant.RoleCustomerUser
)

type Claims struct {
	UserID   string `json:"user_id"`
	TenantID string `json:"tenant_id"`
	Role     Role   `json:"role"`
	// Kind: who minted the token -- none for lm2's sign-in, "scanner" or
	// "device" for the sessions CommerceOS mints itself.
	Kind tenant.TokenKind `json:"kind,omitempty"`
	// Path, when set, makes the token a file link's (FileLinkToken): it
	// reads that one route and nothing else.
	Path string `json:"path,omitempty"`
	jwt.RegisteredClaims
}

const claimsGinKey = "jwt_claims"

// JWT parses and validates the Bearer token from lm2 using HS256.
func JWT(secret []byte) gin.HandlerFunc {
	return func(c *gin.Context) {
		raw := c.GetHeader("Authorization")
		if !strings.HasPrefix(raw, "Bearer ") {
			Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "missing bearer token")
			return
		}

		token := strings.TrimPrefix(raw, "Bearer ")
		claims, err := parse(secret, token)
		if err != nil {
			// Else a file link's ticket (signed with its own key).
			claims, err = ParseFileLink(secret, token)
		}
		if err != nil {
			Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or expired token")
			return
		}
		// A file link's token reads its own file only.
		if claims.Path != "" && (c.Request.URL.Path != claims.Path || (c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead)) {
			Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or expired token")
			return
		}
		// Every user id is a uuid (lm2's, and a scanner's, which is its
		// pairer's): a token without one names no user. Refused here, not
		// sent on to Postgres to fail as a uuid with a 500.
		userID, ok := canonicalUUID(claims.UserID)
		if !ok {
			Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or expired token")
			return
		}
		claims.UserID = userID
		// Every role but super_admin works inside one tenant, so its token
		// must name one (a token without one used to read every tenant): with none, tenant.WithTenant has nothing to
		// scope the rows to. super_admin may come without a tenant, but a
		// tenant it names is a uuid too (never the bypass sentinel).
		if claims.TenantID != "" || claims.Role != RoleSuperAdmin {
			tenantID, ok := canonicalUUID(claims.TenantID)
			if !ok {
				Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "invalid or expired token")
				return
			}
			claims.TenantID = tenantID
		}

		c.Set(claimsGinKey, claims)

		// Propagate tenant + super_admin flag into request context for use in domain layer.
		// TenantID is set regardless of role — lm2 always resolves a company
		// on login, even for super_admin — so code that needs a concrete
		// tenant (e.g. creating a tenant-owned resource) still has one.
		// super_admin additionally gets the bypass flag, which tenant.WithTenant
		// checks first, so RLS bypass is unaffected by TenantID being present.
		ctx := c.Request.Context()
		ctx = tenant.WithTenantID(ctx, claims.TenantID)
		ctx = tenant.WithRole(ctx, claims.Role)
		ctx = tenant.WithUserID(ctx, claims.UserID)
		ctx = tenant.WithTokenKind(ctx, claims.Kind)
		if claims.Role == RoleSuperAdmin {
			ctx = tenant.WithSuperAdmin(ctx)
		}
		c.Request = c.Request.WithContext(ctx)

		c.Next()
	}
}

func parse(secret []byte, token string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return secret, nil
	}, jwt.WithExpirationRequired())
	if err != nil {
		return nil, err
	}
	return claims, nil
}

// fileLinkAudience is the audience of every file link's ticket.
const fileLinkAudience = "file-link"

// fileLinkKey is what file links' tickets are signed with: a key of their
// own, derived from the JWT secret (which lm2 shares), so no other holder
// of that secret takes a ticket for a session, and a session token is no
// ticket.
func fileLinkKey(secret []byte) []byte {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("commerceos/file-link"))
	return m.Sum(nil)
}

// FileLinkToken is the ticket of a file link (api/filelinks): a token as
// the session from, reading only path (GET or HEAD), until expires or the
// session's own end, whichever is first. secret is the JWT's; the ticket
// is signed with the key derived from it (fileLinkKey).
func FileLinkToken(secret []byte, from *Claims, path string, expires time.Time) (string, error) {
	if path == "" {
		return "", errors.New("file link: no path")
	}
	if from.ExpiresAt != nil && from.ExpiresAt.Before(expires) {
		expires = from.ExpiresAt.Time
	}
	claims := Claims{UserID: from.UserID, TenantID: from.TenantID, Role: from.Role, Kind: from.Kind, Path: path,
		RegisteredClaims: jwt.RegisteredClaims{Audience: jwt.ClaimStrings{fileLinkAudience},
			ExpiresAt: jwt.NewNumericDate(expires), IssuedAt: jwt.NewNumericDate(time.Now())}}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(fileLinkKey(secret))
}

// ParseFileLink is a file link's ticket, checked: signed with the key
// derived from secret (never secret itself), for the file-link audience,
// naming a path, not expired.
func ParseFileLink(secret []byte, ticket string) (*Claims, error) {
	claims := &Claims{}
	_, err := jwt.ParseWithClaims(ticket, claims, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return fileLinkKey(secret), nil
	}, jwt.WithExpirationRequired(), jwt.WithAudience(fileLinkAudience))
	if err != nil {
		return nil, err
	}
	if claims.Path == "" {
		return nil, errors.New("file link: not a link's ticket")
	}
	return claims, nil
}

// canonicalUUID is raw in the standard 36-character form, lower case.
// Only that form is a user id (#244): uuid.Parse also reads a urn:uuid:
// prefix, braces and the 32 digits without dashes, which would be stored
// as sent and miss "who made this" comparisons. Upper case is the same id
// and is passed on lower case, as Postgres stores it.
func canonicalUUID(raw string) (string, bool) {
	if len(raw) != 36 {
		return "", false
	}
	id, err := uuid.Parse(raw)
	if err != nil || !strings.EqualFold(id.String(), raw) {
		return "", false
	}
	return id.String(), true
}

// RequireRole aborts with 403 if the caller's role is not in the allowed list.
func RequireRole(roles ...Role) gin.HandlerFunc {
	allowed := make(map[Role]struct{}, len(roles))
	for _, r := range roles {
		allowed[r] = struct{}{}
	}
	return func(c *gin.Context) {
		claims := ClaimsFromGin(c)
		if claims == nil {
			Fail(c, http.StatusUnauthorized, "UNAUTHORIZED", "no claims in context")
			return
		}
		if _, ok := allowed[claims.Role]; !ok {
			Fail(c, http.StatusForbidden, "FORBIDDEN", "insufficient role")
			return
		}
		c.Next()
	}
}

// RequireRoleForWrites lets every authenticated role read (GET/HEAD) but
// requires one of roles for anything that changes state -- for route groups
// where customer_user is read-only (CLAUDE.md: customer_user is read-only
// by default) but reads must stay open to everyone.
func RequireRoleForWrites(roles ...Role) gin.HandlerFunc {
	requireRole := RequireRole(roles...)
	return func(c *gin.Context) {
		if c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead {
			c.Next()
			return
		}
		requireRole(c)
	}
}

func ClaimsFromGin(c *gin.Context) *Claims {
	v, exists := c.Get(claimsGinKey)
	if !exists {
		return nil
	}
	claims, _ := v.(*Claims)
	return claims
}
