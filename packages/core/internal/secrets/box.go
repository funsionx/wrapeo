package secrets

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

type Box struct {
	aead  cipher.AEAD
	keyID string
}

func NewBox(key []byte) (*Box, error) {
	if len(key) != 32 {
		return nil, fmt.Errorf("procedure secret key must contain 32 bytes")
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	aead, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		return nil, err
	}
	digest := sha256.Sum256(key)
	return &Box{aead: aead, keyID: hex.EncodeToString(digest[:8])}, nil
}

func (b *Box) KeyID() string {
	return b.keyID
}

func (b *Box) Seal(slot string, value []byte) ([]byte, error) {
	return b.aead.Seal(nil, nil, value, []byte(slot)), nil
}

func (b *Box) Open(keyID, slot string, data []byte) ([]byte, error) {
	if keyID != b.keyID {
		return nil, fmt.Errorf("procedure secret key is unavailable")
	}
	return b.aead.Open(nil, nil, data, []byte(slot))
}
