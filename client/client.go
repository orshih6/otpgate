// Package client is the Go client for otpgate's HTTP API.
//
//	c := client.New("https://otp.example.com", os.Getenv("OTPGATE_API_KEY"))
//	sent, err := c.Send(ctx, client.SendRequest{Phone: "+97699112233", Channel: "telegram"})
//	…
//	ok, err := c.Verify(ctx, client.VerifyRequest{Phone: "+97699112233", Code: code})
//
// It keeps its own copy of the wire types so it imports nothing internal; its
// test runs against the real router, so the two cannot drift.
package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client talks to one otpgate deployment.
type Client struct {
	BaseURL string
	APIKey  string
	HTTP    *http.Client
}

// New builds a client with a 30-second timeout.
func New(baseURL, apiKey string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), APIKey: apiKey, HTTP: &http.Client{Timeout: 30 * time.Second}}
}

type SendRequest struct {
	Phone   string `json:"phone"`
	Channel string `json:"channel"`
	Locale  string `json:"locale,omitempty"`
}

type SendResponse struct {
	ID          string    `json:"id"`
	Phone       string    `json:"phone"`
	Channel     string    `json:"channel"`
	Status      string    `json:"status"`
	ExpiresAt   time.Time `json:"expires_at"`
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

// Error is any non-2xx answer. Code is the stable machine code from
// docs/api.md (rate_limited, invalid_code, …).
type Error struct {
	Status       int    `json:"-"`
	Code         string `json:"code"`
	Message      string `json:"message"`
	RetryAfter   int    `json:"retry_after,omitempty"`
	AttemptsLeft *int   `json:"attempts_left,omitempty"`
	RequestID    string `json:"request_id,omitempty"`
}

func (e *Error) Error() string {
	return fmt.Sprintf("otpgate: %d %s: %s", e.Status, e.Code, e.Message)
}

// Channels lists the channels the deployment can send on, in display order.
func (c *Client) Channels(ctx context.Context) ([]string, error) {
	var out struct {
		Channels []string `json:"channels"`
	}
	err := c.do(ctx, http.MethodGet, "/channels", nil, &out)
	return out.Channels, err
}

// Send asks for a code to be sent.
func (c *Client) Send(ctx context.Context, req SendRequest) (*SendResponse, error) {
	var out SendResponse
	if err := c.do(ctx, http.MethodPost, "/otp/send", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Verify checks a code. A wrong code is an *Error with Code "invalid_code".
func (c *Client) Verify(ctx context.Context, req VerifyRequest) (*VerifyResponse, error) {
	var out VerifyResponse
	if err := c.do(ctx, http.MethodPost, "/otp/verify", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		buf, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(buf)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("X-API-Key", c.APIKey)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return err
	}
	if resp.StatusCode >= 300 {
		var env struct {
			Error Error `json:"error"`
		}
		if json.Unmarshal(raw, &env) != nil || env.Error.Code == "" {
			env.Error = Error{Code: "unexpected_response", Message: strings.TrimSpace(string(raw))}
		}
		env.Error.Status = resp.StatusCode
		return &env.Error
	}
	return json.Unmarshal(raw, out)
}
