package domain

import (
	"crypto/sha256"
	"fmt"
	"time"

	"github.com/google/uuid"
)

type KeyStatus string

const (
	KeyStatusActive   KeyStatus = "active"
	KeyStatusDisabled KeyStatus = "disabled"
	KeyStatusExpired  KeyStatus = "expired"
	KeyStatusRevoked  KeyStatus = "revoked"
	KeyStatusRotating KeyStatus = "rotating"
)

type VirtualKey struct {
	ID        uuid.UUID  `json:"id"`
	UserID    uuid.UUID  `json:"user_id"`
	KeyHash   string     `json:"-"`
	KeyPrefix string     `json:"key_prefix"`
	Name      string     `json:"name"`
	Status    KeyStatus  `json:"status"`
	ExpiresAt *time.Time `json:"expires_at"`
	CreatedAt time.Time  `json:"created_at"`
	UpdatedAt time.Time  `json:"updated_at"`
}

type KeyPermission struct {
	ID              uuid.UUID `json:"id"`
	KeyID           uuid.UUID `json:"key_id"`
	RPMLimit        int       `json:"rpm_limit"`
	TPMLimit        int       `json:"tpm_limit"`
	MaxConcurrent   int       `json:"max_concurrent"`
	MaxOutputTokens int       `json:"max_output_tokens"`
	AllowStreaming  bool      `json:"allow_streaming"`
	UpdatedAt       time.Time `json:"updated_at"`
}

func (k *VirtualKey) IsUsable() bool {
	switch k.Status {
	case KeyStatusActive:
		if k.ExpiresAt != nil && time.Now().After(*k.ExpiresAt) {
			return false
		}
		return true
	case KeyStatusRotating:
		if k.ExpiresAt != nil && time.Now().After(*k.ExpiresAt) {
			return false
		}
		return true
	default:
		return false
	}
}

func (k *VirtualKey) MaskedPrefix() string {
	if len(k.KeyPrefix) < 8 {
		return k.KeyPrefix + "****"
	}
	return k.KeyPrefix[:8] + "****"
}

func HashKey(plaintextKey string) string {
	h := sha256.Sum256([]byte(plaintextKey))
	return fmt.Sprintf("%x", h)
}

func PrefixKey(plaintextKey string) string {
	if len(plaintextKey) < 16 {
		return plaintextKey
	}
	return plaintextKey[:8] + "..." + plaintextKey[len(plaintextKey)-4:]
}

func GenerateKey() string {
	raw := uuid.New().String() + "-" + uuid.New().String()
	return "sk-" + fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))[:40]
}
