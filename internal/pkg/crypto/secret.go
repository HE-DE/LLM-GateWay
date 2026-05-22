package crypto

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"strings"
)

const secretCipherPrefix = "enc:v1:"

var ErrMissingSecretMaterial = errors.New("missing secret encryption material")

type SecretCodec struct {
	material string
}

func NewSecretCodec(material string) *SecretCodec {
	return &SecretCodec{material: material}
}

func (c *SecretCodec) Encrypt(plaintext string) (string, error) {
	aead, err := c.aead()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, aead.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return "", fmt.Errorf("generate secret nonce: %w", err)
	}
	sealed := aead.Seal(nonce, nonce, []byte(plaintext), nil)
	return secretCipherPrefix + base64.RawStdEncoding.EncodeToString(sealed), nil
}

func (c *SecretCodec) Decrypt(value string) (string, error) {
	if !strings.HasPrefix(value, secretCipherPrefix) {
		return value, nil
	}
	aead, err := c.aead()
	if err != nil {
		return "", err
	}
	encoded := strings.TrimPrefix(value, secretCipherPrefix)
	sealed, err := base64.RawStdEncoding.DecodeString(encoded)
	if err != nil {
		return "", fmt.Errorf("decode secret: %w", err)
	}
	if len(sealed) < aead.NonceSize() {
		return "", errors.New("invalid secret ciphertext")
	}
	nonce := sealed[:aead.NonceSize()]
	ciphertext := sealed[aead.NonceSize():]
	plaintext, err := aead.Open(nil, nonce, ciphertext, nil)
	if err != nil {
		return "", fmt.Errorf("decrypt secret: %w", err)
	}
	return string(plaintext), nil
}

func (c *SecretCodec) aead() (cipher.AEAD, error) {
	if c == nil || c.material == "" {
		return nil, ErrMissingSecretMaterial
	}
	key := sha256.Sum256([]byte(c.material))
	block, err := aes.NewCipher(key[:])
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}
