package iam

import (
	"fmt"

	iamDomain "github.com/adirkuhn/commerceos/domain/iam"
	"github.com/adirkuhn/commerceos/internal/tenant"
)

// RefreshScannerSessionUseCase reissues the caller's own scanner-session
// token with a fresh scannerSessionTTL expiry, same identity claims. Unlike
// ClaimPairingCodeUseCase (public, no identity yet), this always runs behind
// middleware.JWT -- the caller already proved who they are, so there's no DB
// lookup here, just a re-mint off the claims the handler already validated.
// Only a scanner session is renewed: any other token (a person's sign-in,
// a phone's 1h session) would become a scanner session that renews itself
// for as long as it is used.
type RefreshScannerSessionUseCase struct {
	jwtSecret []byte
}

func NewRefreshScannerSessionUseCase(jwtSecret []byte) *RefreshScannerSessionUseCase {
	return &RefreshScannerSessionUseCase{jwtSecret: jwtSecret}
}

func (uc *RefreshScannerSessionUseCase) Execute(userID, tenantID, role string, kind tenant.TokenKind) (string, error) {
	if kind != tenant.TokenKindScanner {
		return "", iamDomain.ErrScannerSessionRequired
	}
	token, err := mintScannerToken(userID, tenantID, role, uc.jwtSecret)
	if err != nil {
		return "", fmt.Errorf("refreshScannerSession: %w", err)
	}
	return token, nil
}
