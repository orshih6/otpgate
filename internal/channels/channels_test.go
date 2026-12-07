package channels

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type captured struct {
	path    string
	headers http.Header
	body    map[string]any
	raw     []byte
}

// fakeProvider answers every request with status/answer and records it.
func fakeProvider(t *testing.T, status int, answer string) (*httptest.Server, *captured) {
	t.Helper()
	got := &captured{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got.path, got.headers = r.URL.Path, r.Header.Clone()
		got.raw, _ = io.ReadAll(r.Body)
		_ = json.Unmarshal(got.raw, &got.body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, answer)
	}))
	t.Cleanup(srv.Close)
	return srv, got
}

var msg = Message{ID: "6a1c1a7e-0000-4000-8000-000000000001", To: "+97699112233", Code: "482913", TTL: 5 * time.Minute, Locale: "mn"}

// noSecrets fails when the token or the code leaks into what gets stored.
func noSecrets(t *testing.T, res Result, err error, secrets ...string) {
	t.Helper()
	stored := string(res.Response)
	if err != nil {
		stored += err.Error()
		var se *SendError
		if errors.As(err, &se) {
			stored += string(se.Response)
		}
	}
	for _, s := range secrets {
		if strings.Contains(stored, s) {
			t.Fatalf("stored evidence contains a secret %q: %s", s, stored)
		}
	}
}

func TestTelegramSend(t *testing.T) {
	srv, got := fakeProvider(t, 200, `{"ok":true,"result":{"request_id":"req-1","phone_number":"97699112233","request_cost":0.01}}`)
	tg := Telegram{Token: "tg-secret", BaseURL: srv.URL, HTTP: srv.Client()}
	res, err := tg.Send(context.Background(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if got.path != "/sendVerificationMessage" || got.headers.Get("Authorization") != "Bearer tg-secret" {
		t.Fatalf("request: %s %v", got.path, got.headers)
	}
	if got.body["phone_number"] != "+97699112233" || got.body["code"] != "482913" || got.body["ttl"] != float64(300) {
		t.Fatalf("body: %v", got.body)
	}
	if res.ProviderRef != "req-1" {
		t.Fatalf("ref = %q", res.ProviderRef)
	}
	noSecrets(t, res, err, "tg-secret")
}

func TestTelegramErrors(t *testing.T) {
	for _, tc := range []struct {
		answer      string
		unreachable bool
	}{
		{`{"ok":false,"error":"PHONE_NUMBER_INVALID"}`, true},
		{`{"ok":false,"error":"ACCESS_TOKEN_INVALID"}`, false},
		{`not json`, false},
	} {
		srv, _ := fakeProvider(t, 400, tc.answer)
		res, err := Telegram{Token: "tg-secret", BaseURL: srv.URL, HTTP: srv.Client()}.Send(context.Background(), msg)
		if err == nil {
			t.Fatalf("%s: want an error", tc.answer)
		}
		if errors.Is(err, ErrUnreachable) != tc.unreachable {
			t.Fatalf("%s: unreachable = %v, want %v", tc.answer, !tc.unreachable, tc.unreachable)
		}
		noSecrets(t, res, err, "tg-secret", msg.Code)
	}
}

func TestTelegramClampsTTL(t *testing.T) {
	srv, got := fakeProvider(t, 200, `{"ok":true,"result":{"request_id":"r"}}`)
	m := msg
	m.TTL = 2 * time.Hour
	if _, err := (Telegram{Token: "x", BaseURL: srv.URL, HTTP: srv.Client()}).Send(context.Background(), m); err != nil {
		t.Fatal(err)
	}
	if got.body["ttl"] != float64(3600) {
		t.Fatalf("ttl = %v, want 3600", got.body["ttl"])
	}
}

func TestWhatsAppSend(t *testing.T) {
	srv, got := fakeProvider(t, 200, `{"messaging_product":"whatsapp","contacts":[{"input":"97699112233","wa_id":"97699112233"}],"messages":[{"id":"wamid.ABC"}]}`)
	wa := WhatsApp{Token: "wa-secret", PhoneNumberID: "1234", Template: "otp_code", Language: "en_US", APIVersion: "v23.0", BaseURL: srv.URL, HTTP: srv.Client()}
	res, err := wa.Send(context.Background(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if got.path != "/v23.0/1234/messages" || got.headers.Get("Authorization") != "Bearer wa-secret" {
		t.Fatalf("request: %s", got.path)
	}
	if got.body["to"] != "97699112233" || got.body["type"] != "template" {
		t.Fatalf("body: %v", got.body)
	}
	// The code must be in the body AND the button parameter, or Meta refuses.
	if n := strings.Count(string(got.raw), `"text":"482913"`); n != 2 {
		t.Fatalf("code appears %d times, want 2: %s", n, got.raw)
	}
	if !strings.Contains(string(got.raw), `"sub_type":"url"`) {
		t.Fatalf("button component missing: %s", got.raw)
	}
	if res.ProviderRef != "wamid.ABC" {
		t.Fatalf("ref = %q", res.ProviderRef)
	}
	noSecrets(t, res, err, "wa-secret", msg.Code)
}

func TestWhatsAppErrors(t *testing.T) {
	for _, tc := range []struct {
		answer      string
		unreachable bool
	}{
		{`{"error":{"message":"Recipient phone number not in allowed list","code":131030}}`, true},
		{`{"error":{"message":"Invalid OAuth access token","code":190}}`, false},
	} {
		srv, _ := fakeProvider(t, 400, tc.answer)
		wa := WhatsApp{Token: "wa-secret", PhoneNumberID: "1", Template: "t", Language: "en_US", APIVersion: "v23.0", BaseURL: srv.URL, HTTP: srv.Client()}
		res, err := wa.Send(context.Background(), msg)
		if err == nil || errors.Is(err, ErrUnreachable) != tc.unreachable {
			t.Fatalf("%s: err = %v", tc.answer, err)
		}
		noSecrets(t, res, err, "wa-secret", msg.Code)
	}
}

func TestViberSend(t *testing.T) {
	srv, got := fakeProvider(t, 200, `{"bulkId":"b","messages":[{"messageId":"ib-1","destination":"97699112233","status":{"groupName":"PENDING","name":"PENDING_ACCEPTED","description":"Message sent to next instance"}}]}`)
	vb := Viber{BaseURL: srv.URL, APIKey: "ib-secret", Sender: "Wellzo", HTTP: srv.Client()}
	res, err := vb.Send(context.Background(), msg)
	if err != nil {
		t.Fatal(err)
	}
	if got.path != "/viber/2/messages" || got.headers.Get("Authorization") != "App ib-secret" {
		t.Fatalf("request: %s %v", got.path, got.headers)
	}
	if !strings.Contains(string(got.raw), "Таны баталгаажуулах код: 482913") || !strings.Contains(string(got.raw), `"to":"97699112233"`) {
		t.Fatalf("body: %s", got.raw)
	}
	if res.ProviderRef != "ib-1" {
		t.Fatalf("ref = %q", res.ProviderRef)
	}
	noSecrets(t, res, err, "ib-secret", msg.Code)
}

func TestViberRejected(t *testing.T) {
	srv, _ := fakeProvider(t, 200, `{"messages":[{"messageId":"ib-2","status":{"groupName":"REJECTED","name":"REJECTED_DESTINATION_NOT_REGISTERED","description":"Destination not registered"}}]}`)
	_, err := Viber{BaseURL: srv.URL, APIKey: "k", Sender: "s", HTTP: srv.Client()}.Send(context.Background(), msg)
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("err = %v, want unreachable", err)
	}
	srv2, _ := fakeProvider(t, 401, `{"requestError":{"serviceException":{"messageId":"UNAUTHORIZED","text":"Invalid login details"}}}`)
	_, err = Viber{BaseURL: srv2.URL, APIKey: "k", Sender: "s", HTTP: srv2.Client()}.Send(context.Background(), msg)
	if err == nil || errors.Is(err, ErrUnreachable) || !strings.Contains(err.Error(), "UNAUTHORIZED") {
		t.Fatalf("err = %v", err)
	}
}

func TestViberTextFallsBackToEnglish(t *testing.T) {
	if got := viberText("fr", "1234", 5); !strings.HasPrefix(got, "Your verification code is 1234") {
		t.Fatal(got)
	}
	if got := viberText("mn-MN", "1234", 5); !strings.Contains(got, "1234") || strings.HasPrefix(got, "Your") {
		t.Fatal(got)
	}
}

func TestWebhookSignsAndMaps(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	srv, got := fakeProvider(t, 202, `{"accepted":true}`)
	wh := Webhook{URL: srv.URL + "/sms", Secret: "wh-secret", HTTP: srv.Client(), Now: func() time.Time { return now }}
	if _, err := wh.Send(context.Background(), msg); err != nil {
		t.Fatal(err)
	}
	if got.headers.Get("X-Otpgate-Timestamp") != "1800000000" {
		t.Fatalf("timestamp = %q", got.headers.Get("X-Otpgate-Timestamp"))
	}
	if want := SignWebhook("wh-secret", now.Unix(), got.raw); got.headers.Get("X-Otpgate-Signature") != want {
		t.Fatalf("signature does not verify")
	}
	if got.body["code"] != "482913" || got.body["phone"] != "+97699112233" || got.body["ttl_seconds"] != float64(300) {
		t.Fatalf("body: %v", got.body)
	}

	srv422, _ := fakeProvider(t, 422, `{"error":"not a mobile number"}`)
	_, err := Webhook{URL: srv422.URL, Secret: "s", HTTP: srv422.Client()}.Send(context.Background(), msg)
	if !errors.Is(err, ErrUnreachable) {
		t.Fatalf("422 should be unreachable: %v", err)
	}
	srv500, _ := fakeProvider(t, 500, `oops`)
	_, err = Webhook{URL: srv500.URL, Secret: "s", HTTP: srv500.Client()}.Send(context.Background(), msg)
	if err == nil || errors.Is(err, ErrUnreachable) {
		t.Fatalf("500 should be a plain failure: %v", err)
	}
}

func TestTransportFailureHidesURL(t *testing.T) {
	wa := WhatsApp{Token: "t", PhoneNumberID: "secret-account-id", Template: "x", Language: "en_US", APIVersion: "v23.0",
		BaseURL: "http://127.0.0.1:1", HTTP: &http.Client{Timeout: time.Second}}
	_, err := wa.Send(context.Background(), msg)
	if err == nil || strings.Contains(err.Error(), "secret-account-id") {
		t.Fatalf("err = %v", err)
	}
}

func TestRegistryConfiguredOrder(t *testing.T) {
	r := NewRegistry(
		WhatsApp{}, // not configured
		Telegram{Token: "x"},
		Webhook{URL: "u", Secret: "s"},
	)
	got := r.Configured()
	if strings.Join(got, ",") != "telegram,webhook" {
		t.Fatalf("configured = %v", got)
	}
	if _, ok := r.Get("whatsapp"); !ok {
		t.Fatal("unconfigured channels are still known")
	}
}

func TestStorableWrapsText(t *testing.T) {
	if string(storable([]byte("plain"))) != `{"raw":"plain"}` {
		t.Fatal(string(storable([]byte("plain"))))
	}
	if storable(nil) != nil {
		t.Fatal("empty should be nil")
	}
}
