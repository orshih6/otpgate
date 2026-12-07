// Package wire is the public shape of every request and response. Models
// never go over the wire directly. Changing a type here changes the contract:
// update client/, docs/api.md and CHANGELOG.md with it.
package wire

import (
	"time"

	"github.com/orshih6/otpgate/internal/models"
)

type ChannelsResponse struct {
	Channels []string `json:"channels"`
}

type SendRequest struct {
	Phone   string `json:"phone"`
	Channel string `json:"channel"`
	Locale  string `json:"locale,omitempty"`
}

type SendResponse struct {
	ID        string    `json:"id"`
	Phone     string    `json:"phone"`
	Channel   string    `json:"channel"`
	Status    string    `json:"status"`
	ExpiresAt time.Time `json:"expires_at"`
	// ResendAfter is the earliest a new code for this phone will be accepted.
	ResendAfter time.Time `json:"resend_after"`
}

type VerifyRequest struct {
	Phone string `json:"phone"`
	Code  string `json:"code"`
}

type VerifyResponse struct {
	Verified   bool      `json:"verified"`
	ID         string    `json:"id"`
	Phone      string    `json:"phone"`
	Channel    string    `json:"channel"`
	VerifiedAt time.Time `json:"verified_at"`
}

// ErrorResponse is every error: {"error":{"code","message",...}}.
type ErrorResponse struct {
	Error ErrorBody `json:"error"`
}

type ErrorBody struct {
	Code         string `json:"code"`
	Message      string `json:"message"`
	RetryAfter   int    `json:"retry_after,omitempty"`
	AttemptsLeft *int   `json:"attempts_left,omitempty"`
	RequestID    string `json:"request_id,omitempty"`
}

// Sent converts a freshly sent row.
func Sent(v *models.Verification, cooldown time.Duration) SendResponse {
	return SendResponse{
		ID: v.ID.String(), Phone: v.Phone, Channel: v.Channel, Status: v.Status,
		ExpiresAt: v.ExpiresAt, ResendAfter: v.CreatedAt.Add(cooldown),
	}
}

// Verified converts a verified row.
func Verified(v *models.Verification) VerifyResponse {
	r := VerifyResponse{Verified: true, ID: v.ID.String(), Phone: v.Phone, Channel: v.Channel}
	if v.VerifiedAt != nil {
		r.VerifiedAt = *v.VerifiedAt
	}
	return r
}
