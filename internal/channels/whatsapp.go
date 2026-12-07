package channels

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// WhatsApp sends an Authentication template through the WhatsApp Cloud API.
//
// WhatsApp only delivers pre-approved templates to a person who has not
// written to you, so the copy lives in Meta's template manager, not here. The
// template must be in the Authentication category with a copy-code (or
// one-tap) button; its code goes in both the body and the button parameter.
type WhatsApp struct {
	Token         string
	PhoneNumberID string
	Template      string
	// Language must be the approved template's language code, e.g. en_US.
	Language   string
	APIVersion string
	BaseURL    string
	HTTP       *http.Client
}

func (WhatsApp) Name() string { return "whatsapp" }

func (w WhatsApp) Configured() bool {
	return w.Token != "" && w.PhoneNumberID != "" && w.Template != ""
}

type whatsappAnswer struct {
	Messages []struct {
		ID string `json:"id"`
	} `json:"messages"`
	Error *struct {
		Message string `json:"message"`
		Code    int    `json:"code"`
	} `json:"error"`
}

// Error codes that say the recipient cannot get the message. 131026 is
// "message undeliverable" (no WhatsApp on the number, among others); 131030 is
// a test number's allow-list refusing the recipient.
var whatsappUnreachable = map[int]bool{131026: true, 131030: true}

func (w WhatsApp) Send(ctx context.Context, m Message) (Result, error) {
	param := []map[string]string{{"type": "text", "text": m.Code}}
	body := map[string]any{
		"messaging_product": "whatsapp",
		"recipient_type":    "individual",
		"to":                digits(m.To),
		"type":              "template",
		"template": map[string]any{
			"name":     w.Template,
			"language": map[string]string{"code": w.Language},
			"components": []map[string]any{
				{"type": "body", "parameters": param},
				// Meta stores a copy-code button as a URL button, so the
				// sub_type is "url" even though nothing here is a link.
				{"type": "button", "sub_type": "url", "index": "0", "parameters": param},
			},
		},
	}
	url := fmt.Sprintf("%s/%s/%s/messages", strings.TrimRight(w.BaseURL, "/"), w.APIVersion, w.PhoneNumberID)
	status, raw, err := postJSON(ctx, w.HTTP, url, map[string]string{"Authorization": "Bearer " + w.Token}, body)
	if err != nil {
		return Result{}, transportError(w.Name(), err)
	}
	var ans whatsappAnswer
	_ = json.Unmarshal(raw, &ans)
	if status >= 200 && status < 300 && len(ans.Messages) > 0 && ans.Error == nil {
		return Result{ProviderRef: ans.Messages[0].ID, Response: storable(raw)}, nil
	}
	e := &SendError{Channel: w.Name(), Status: status, Detail: "unexpected answer", Response: storable(raw)}
	if ans.Error != nil {
		e.Detail = fmt.Sprintf("%d %s", ans.Error.Code, ans.Error.Message)
		e.Unreachable = whatsappUnreachable[ans.Error.Code]
	}
	return Result{}, e
}
