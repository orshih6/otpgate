package channels

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
)

// Viber sends a Viber Business Message through Infobip, the largest Viber
// partner. Viber has no public API of its own for business messages.
//
// ⚠️ Viber charges transactional messages at the promotional rate unless
// they use a template registered through Infobip; the text below is what that
// template should be registered as.
type Viber struct {
	// BaseURL is the account's own Infobip host, e.g. https://xxxxx.api.infobip.com.
	BaseURL string
	APIKey  string
	// Sender is the Viber business sender name Infobip registered for you
	// (IBSelfServe on a free trial).
	Sender string
	HTTP   *http.Client
}

func (Viber) Name() string { return "viber" }

func (v Viber) Configured() bool { return v.BaseURL != "" && v.APIKey != "" && v.Sender != "" }

// viberText is the message per language. Viber, unlike WhatsApp and Telegram,
// takes free text, so the copy is ours.
func viberText(locale, code string, minutes int) string {
	switch strings.ToLower(strings.SplitN(locale, "-", 2)[0]) {
	case "mn":
		return fmt.Sprintf("Таны баталгаажуулах код: %s. %d минутын дотор хүчинтэй. Энэ кодыг хэнд ч бүү хэл.", code, minutes)
	default:
		return fmt.Sprintf("Your verification code is %s. It expires in %d minutes. Do not share it with anyone.", code, minutes)
	}
}

type infobipAnswer struct {
	Messages []struct {
		MessageID string `json:"messageId"`
		Status    struct {
			GroupName   string `json:"groupName"`
			Name        string `json:"name"`
			Description string `json:"description"`
		} `json:"status"`
	} `json:"messages"`
	RequestError *struct {
		ServiceException struct {
			MessageID string `json:"messageId"`
			Text      string `json:"text"`
		} `json:"serviceException"`
	} `json:"requestError"`
}

func (v Viber) Send(ctx context.Context, m Message) (Result, error) {
	minutes := int(m.TTL.Minutes())
	if minutes < 1 {
		minutes = 1
	}
	body := map[string]any{
		"messages": []map[string]any{{
			"sender":       v.Sender,
			"destinations": []map[string]string{{"to": digits(m.To)}},
			"content":      map[string]string{"type": "TEXT", "text": viberText(m.Locale, m.Code, minutes)},
		}},
	}
	status, raw, err := postJSON(ctx, v.HTTP, strings.TrimRight(v.BaseURL, "/")+"/viber/2/messages",
		map[string]string{"Authorization": "App " + v.APIKey}, body)
	if err != nil {
		return Result{}, transportError(v.Name(), err)
	}
	var ans infobipAnswer
	_ = json.Unmarshal(raw, &ans)
	if status >= 200 && status < 300 && len(ans.Messages) > 0 {
		st := ans.Messages[0].Status
		if st.GroupName != "REJECTED" {
			return Result{ProviderRef: ans.Messages[0].MessageID, Response: storable(raw)}, nil
		}
		return Result{}, &SendError{
			Channel: v.Name(), Status: status, Detail: st.Name + ": " + st.Description, Response: storable(raw),
			Unreachable: strings.Contains(st.Name, "DESTINATION"),
		}
	}
	detail := "unexpected answer"
	if ans.RequestError != nil {
		detail = ans.RequestError.ServiceException.MessageID + ": " + ans.RequestError.ServiceException.Text
	}
	return Result{}, &SendError{Channel: v.Name(), Status: status, Detail: detail, Response: storable(raw)}
}
