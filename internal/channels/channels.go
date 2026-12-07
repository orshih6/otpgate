// Package channels delivers a code to a phone. Each provider is one file that
// implements Channel; the core never sees a provider's own vocabulary.
//
// Rules every adapter keeps:
//   - Send never logs the code, and never returns it or a credential in its
//     Result or its error: both are written to the audit row.
//   - A refusal that is about the RECIPIENT (no account on the app, a number the
//     app rejects) is ErrUnreachable, because retrying cannot help. Anything
//     else is an ordinary error.
package channels

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"
)

// Message is one code to deliver.
type Message struct {
	// ID is the verification id; adapters that accept a reference pass it on.
	ID string
	// To is E.164, with the leading '+'.
	To     string
	Code   string
	TTL    time.Duration
	Locale string
}

// Result is what a provider answered on success.
type Result struct {
	// ProviderRef is the provider's own id for the message, when it gives one.
	ProviderRef string
	// Response is the provider's answer, safe to store.
	Response json.RawMessage
}

// Channel is one way of delivering a code.
type Channel interface {
	Name() string
	// Configured reports whether this deployment has the credentials it needs.
	Configured() bool
	Send(ctx context.Context, m Message) (Result, error)
}

// ErrUnreachable marks a refusal about the recipient, not about us.
var ErrUnreachable = errors.New("recipient cannot receive codes on this channel")

// SendError is a failed send with whatever evidence the provider gave.
type SendError struct {
	Channel     string
	Status      int // provider HTTP status; 0 when the transport failed
	Detail      string
	Response    json.RawMessage
	Unreachable bool
}

func (e *SendError) Error() string {
	if e.Status == 0 {
		return fmt.Sprintf("%s: %s", e.Channel, e.Detail)
	}
	return fmt.Sprintf("%s: status %d: %s", e.Channel, e.Status, e.Detail)
}

// Is lets errors.Is(err, ErrUnreachable) read the flag.
func (e *SendError) Is(target error) bool { return target == ErrUnreachable && e.Unreachable }

// Registry holds the channels in the order they are offered.
type Registry struct {
	order  []string
	byName map[string]Channel
}

// NewRegistry builds a registry from channels in display order.
func NewRegistry(chs ...Channel) *Registry {
	r := &Registry{byName: map[string]Channel{}}
	for _, c := range chs {
		if _, dup := r.byName[c.Name()]; dup {
			panic("channels: duplicate channel " + c.Name())
		}
		r.order = append(r.order, c.Name())
		r.byName[c.Name()] = c
	}
	return r
}

// Get returns a channel by name.
func (r *Registry) Get(name string) (Channel, bool) {
	c, ok := r.byName[name]
	return c, ok
}

// Configured lists the names of the channels this deployment can send on.
func (r *Registry) Configured() []string {
	out := []string{}
	for _, name := range r.order {
		if r.byName[name].Configured() {
			out = append(out, name)
		}
	}
	return out
}

// maxStored caps what is kept of a provider's answer.
const maxStored = 4 << 10

// postJSON sends body and returns the status and the (capped) answer.
func postJSON(ctx context.Context, client *http.Client, url string, headers map[string]string, body any) (int, []byte, error) {
	buf, err := json.Marshal(body)
	if err != nil {
		return 0, nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(buf))
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := client.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxStored))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, raw, nil
}

// storable turns a provider's answer into JSON that a jsonb column accepts: a
// non-JSON body is kept as a string under "raw".
func storable(raw []byte) json.RawMessage {
	if len(raw) == 0 {
		return nil
	}
	if json.Valid(raw) {
		return json.RawMessage(raw)
	}
	wrapped, _ := json.Marshal(map[string]string{"raw": string(raw)})
	return wrapped
}

// transportError describes a failed call without the URL, which for some
// providers carries account ids.
func transportError(channel string, err error) *SendError {
	var ue interface{ Unwrap() error }
	detail := err.Error()
	if errors.As(err, &ue) && ue.Unwrap() != nil {
		detail = ue.Unwrap().Error()
	}
	return &SendError{Channel: channel, Detail: "transport: " + detail}
}

func ttlSeconds(d time.Duration, min, max int) int {
	s := int(d / time.Second)
	if s < min {
		return min
	}
	if s > max {
		return max
	}
	return s
}

func digits(e164 string) string {
	if len(e164) > 0 && e164[0] == '+' {
		return e164[1:]
	}
	return e164
}
