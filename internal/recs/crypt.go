package recs

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"errors"
)

func gcm(secret string) (cipher.AEAD, error) {
	if secret == "" {
		return nil, errors.New("no secret key")
	}
	key := sha256.Sum256([]byte(secret))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// seal encrypts text under a key derived from secret.
func seal(secret, text string) ([]byte, error) {
	a, err := gcm(secret)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, a.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return nil, err
	}
	return a.Seal(nonce, nonce, []byte(text), nil), nil
}

func open(secret string, sealed []byte) (string, error) {
	a, err := gcm(secret)
	if err != nil {
		return "", err
	}
	if len(sealed) < a.NonceSize() {
		return "", errors.New("the stored password is damaged")
	}
	text, err := a.Open(nil, sealed[:a.NonceSize()], sealed[a.NonceSize():], nil)
	if err != nil {
		return "", errors.New("the stored password cannot be read with this DREDGE_SECRET_KEY")
	}
	return string(text), nil
}
