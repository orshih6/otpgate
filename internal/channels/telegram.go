package channels

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
)

// Telegram sends through the Telegram Gateway API
// (https://core.telegram.org/gateway/api). Telegram writes the message
// around our code, in the recipient's own Telegram language, so Locale is
// unused. A message not delivered within its ttl is refunded.
type Telegram struct {
	Token string
	// SenderUsername is an optional verified channel the code is sent from.
	SenderUsername string
	BaseURL        string
	HTTP           *http.Client
}

func (Telegram) Name() string { return "telegram" }

func (t Telegram) Configured() bool { return t.Token != "" }

type telegramAnswer struct {
	OK     bool   `json:"ok"`
	Error  string `json:"error"`
	Result struct {
		RequestID string `json:"request_id"`
	} `json:"result"`
}

func (t Telegram) Send(ctx context.Context, m Message) (Result, error) {
	body := map[string]any{
		"phone_number": m.To,
		"code":         m.Code,
		"ttl":          ttlSeconds(m.TTL, 30, 3600),
		"payload":      m.ID,
	}
	if t.SenderUsername != "" {
		body["sender_username"] = t.SenderUsername
	}
	status, raw, err := postJSON(ctx, t.HTTP, strings.TrimRight(t.BaseURL, "/")+"/sendVerificationMessage",
		map[string]string{"Authorization": "Bearer " + t.Token}, body)
	if err != nil {
		return Result{}, transportError(t.Name(), err)
	}
	var ans telegramAnswer
	if jerr := json.Unmarshal(raw, &ans); jerr != nil || !ans.OK {
		detail := ans.Error
		if detail == "" {
			detail = "unexpected answer"
		}
		return Result{}, &SendError{
			Channel: t.Name(), Status: status, Detail: detail, Response: storable(raw),
			// The Gateway names recipient problems PHONE_NUMBER_*; everything
			// else (ACCESS_TOKEN_INVALID, balance, flood) is ours.
			Unreachable: strings.HasPrefix(ans.Error, "PHONE_NUMBER"),
		}
	}
	return Result{ProviderRef: ans.Result.RequestID, Response: storable(raw)}, nil
}
