package crypto

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

func GenerateVirtualKey() string {
	raw := make([]byte, 24)
	if _, err := rand.Read(raw); err != nil {
		panic(fmt.Errorf("generate virtual key: %w", err))
	}
	return "sk-" + hex.EncodeToString(raw)
}

func HashKey(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}

func PrefixKey(plaintext string) string {
	if len(plaintext) <= 16 {
		return plaintext
	}
	return plaintext[:8] + "..." + plaintext[len(plaintext)-4:]
}

func MaskKey(prefix string) string {
	if len(prefix) <= 8 {
		return prefix + "****"
	}
	return prefix[:8] + "****"
}
