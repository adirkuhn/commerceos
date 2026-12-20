package tenant

import "context"

// TokenKind is who minted a JWT. lm2's sign-in tokens carry none; the
// tokens CommerceOS mints itself say what they are (claim "kind").
type TokenKind string

const (
	TokenKindScanner TokenKind = "scanner" // a paired scanner's session
	TokenKindDevice  TokenKind = "device"  // a phone's session
)

const tokenKindKey contextKey = "token_kind"

func WithTokenKind(ctx context.Context, kind TokenKind) context.Context {
	return context.WithValue(ctx, tokenKindKey, kind)
}

func TokenKindFromContext(ctx context.Context) TokenKind {
	v, _ := ctx.Value(tokenKindKey).(TokenKind)
	return v
}

// IsPersonalSignIn: the request carries a person's own lm2 sign-in, not a
// token CommerceOS minted. Any kind at all, known or not, fails closed.
func IsPersonalSignIn(ctx context.Context) bool {
	return TokenKindFromContext(ctx) == ""
}
