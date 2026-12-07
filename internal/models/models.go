// Package models holds the GORM row types. They never go over the wire
// directly; internal/wire converts them.
package models

import (
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
)

// Verification statuses. A row past expires_at keeps its status; expiry is
// read from the clock, not written.
const (
	StatusPending    = "pending"
	StatusSent       = "sent"
	StatusSendFailed = "send_failed"
	StatusVerified   = "verified"
	StatusSuperseded = "superseded"
	StatusLocked     = "locked"
)

// Verification is one code sent to one phone through one channel.
type Verification struct {
	ID               uuid.UUID `gorm:"type:uuid;primaryKey"`
	Phone            string
	Channel          string
	Locale           string
	CodeHash         string
	Status           string
	Attempts         int
	MaxAttempts      int
	ExpiresAt        time.Time
	ProviderRef      *string
	ProviderResponse datatypes.JSON
	Error            *string
	CreatedAt        time.Time
	SentAt           *time.Time
	VerifiedAt       *time.Time
}

// All lists every model, for tests that empty the schema.
func All() []any { return []any{&Verification{}} }
