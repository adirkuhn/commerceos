package crypto

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/x509"
	"encoding/pem"
	"errors"
)

// ErrNotSigningKey reports text that is not a PEM-encoded Ed25519 private
// key in PKCS#8, the form NewSigningKey makes.
var ErrNotSigningKey = errors.New("not a PEM-encoded Ed25519 private key")

// NewSigningKey makes an Ed25519 key pair for signing requests and returns
// its private key as PKCS#8 PEM, the form `openssl genpkey -algorithm
// ed25519` writes. The public key is derived from it (SigningPublicKey),
// so only this is kept.
func NewSigningKey() (string, error) {
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	der, err := x509.MarshalPKCS8PrivateKey(priv)
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der})), nil
}

// ParseSigningKey reads a private key NewSigningKey made.
func ParseSigningKey(privatePEM string) (ed25519.PrivateKey, error) {
	block, _ := pem.Decode([]byte(privatePEM))
	if block == nil || block.Type != "PRIVATE KEY" {
		return nil, ErrNotSigningKey
	}
	key, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if err != nil {
		return nil, ErrNotSigningKey
	}
	priv, ok := key.(ed25519.PrivateKey)
	if !ok {
		return nil, ErrNotSigningKey
	}
	return priv, nil
}

// SigningPublicKey is the public half of a signing key as PEM ("PUBLIC
// KEY", PKIX), what `openssl pkey -pubout` writes and a bank is given.
func SigningPublicKey(privatePEM string) (string, error) {
	priv, err := ParseSigningKey(privatePEM)
	if err != nil {
		return "", err
	}
	der, err := x509.MarshalPKIXPublicKey(priv.Public())
	if err != nil {
		return "", err
	}
	return string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: der})), nil
}
