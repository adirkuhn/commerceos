package iam

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"regexp"
)

// newDeviceSecret is 32 random bytes in base64url: a device token or a
// one-time code.
func newDeviceSecret() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("newDeviceSecret: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// hashDeviceSecret is what is stored of a token or code: its sha256 in hex.
func hashDeviceSecret(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}

// challengePattern: base64url of a sha256, unpadded (43 characters).
var challengePattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

func validChallenge(challenge string) bool { return challengePattern.MatchString(challenge) }

// verifierMatches: base64url(sha256(verifier)) is the challenge (PKCE S256).
func verifierMatches(verifier, challenge string) bool {
	if verifier == "" {
		return false
	}
	sum := sha256.Sum256([]byte(verifier))
	got := base64.RawURLEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(challenge)) == 1
}
