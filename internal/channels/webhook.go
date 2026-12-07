package channels

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"time"
)

// Webhook hands the code to an HTTP endpoint you run — the way to plug in an
// SMS gateway, or any channel this project does not ship.
//
// The request is signed: X-Otpgate-Signature is hex(HMAC-SHA256(secret,
// timestamp + "." + body)) and X-Otpgate-Timestamp the Unix seconds it was
// made. Answer 2xx when you accepted it, 422 when the number cannot get it
// (no retry helps), anything else for a failure.
type Webhook struct {
	URL    string
	Secret string
	HTTP   *http.Client
	Now    func() time.Time
}

func (Webhook) Name() string { return "webhook" }

func (w Webhook) Configured() bool { return w.URL != "" && w.Secret != "" }

// WebhookPayload is the body the endpoint receives.
type WebhookPayload struct {
	ID         string `json:"id"`
	Phone      string `json:"phone"`
	Code       string `json:"code"`
	TTLSeconds int    `json:"ttl_seconds"`
	Locale     string `json:"locale,omitempty"`
}

// SignWebhook computes the signature header for a body; exported so receivers
// written in Go can verify with the same function.
func SignWebhook(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	fmt.Fprintf(mac, "%d.", timestamp)
	mac.Write(body)
	return hex.EncodeToString(mac.Sum(nil))
}

func (w Webhook) Send(ctx context.Context, m Message) (Result, error) {
	body, err := json.Marshal(WebhookPayload{
		ID: m.ID, Phone: m.To, Code: m.Code, TTLSeconds: int(m.TTL / time.Second), Locale: m.Locale,
	})
	if err != nil {
		return Result{}, err
	}
	now := time.Now
	if w.Now != nil {
		now = w.Now
	}
	ts := now().Unix()
	status, raw, err := postJSON(ctx, w.HTTP, w.URL, map[string]string{
		"X-Otpgate-Timestamp": strconv.FormatInt(ts, 10),
		"X-Otpgate-Signature": SignWebhook(w.Secret, ts, body),
	}, json.RawMessage(body))
	if err != nil {
		return Result{}, transportError(w.Name(), err)
	}
	if status >= 200 && status < 300 {
		return Result{Response: storable(raw)}, nil
	}
	return Result{}, &SendError{
		Channel: w.Name(), Status: status, Detail: "endpoint refused", Response: storable(raw),
		Unreachable: status == http.StatusUnprocessableEntity,
	}
}
