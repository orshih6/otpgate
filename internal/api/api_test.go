package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/orshih6/otpgate/internal/channels"
	"github.com/orshih6/otpgate/internal/otp"
	"github.com/orshih6/otpgate/internal/testsupport"
)

func TestMain(m *testing.M) { os.Exit(testsupport.Run(m)) }

type recorder struct {
	mu   sync.Mutex
	last string
}

func (*recorder) Name() string     { return "console" }
func (*recorder) Configured() bool { return true }
func (r *recorder) Send(_ context.Context, m channels.Message) (channels.Result, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.last = m.Code
	return channels.Result{}, nil
}

const key = "test-key"

func newServer(t *testing.T, withDB bool) (*httptest.Server, *recorder) {
	t.Helper()
	rec := &recorder{}
	svc := &otp.Service{
		Channels: channels.NewRegistry(channels.Telegram{}, rec),
		Limits:   otp.Limits{TTL: 5 * time.Minute, CodeLength: 6, MaxAttempts: 3, Cooldown: time.Minute},
		Pepper:   []byte("p"),
		Log:      testsupport.Logger(),
	}
	if withDB {
		svc.DB = testsupport.DB(t)
	}
	srv := httptest.NewServer(NewHandler(svc, []string{"old-key", key}, 10*time.Second, testsupport.Logger()).Routes())
	t.Cleanup(srv.Close)
	return srv, rec
}

func call(t *testing.T, srv *httptest.Server, method, path, apiKey, body string) (int, map[string]any, http.Header) {
	t.Helper()
	req, _ := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if apiKey != "" {
		req.Header.Set(HeaderAPIKey, apiKey)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out, resp.Header
}

func errCode(out map[string]any) string {
	e, _ := out["error"].(map[string]any)
	s, _ := e["code"].(string)
	return s
}

func TestAuth(t *testing.T) {
	srv, _ := newServer(t, false)
	for _, k := range []string{"", "wrong", key + "x"} {
		if st, out, _ := call(t, srv, "GET", "/channels", k, ""); st != 401 || errCode(out) != "unauthorized" {
			t.Fatalf("key %q: %d %v", k, st, out)
		}
	}
	for _, k := range []string{key, "old-key"} {
		if st, _, _ := call(t, srv, "GET", "/channels", k, ""); st != 200 {
			t.Fatalf("key %q: %d", k, st)
		}
	}
	if st, _, _ := call(t, srv, "GET", "/healthz", "", ""); st != 200 {
		t.Fatal("healthz needs no key")
	}
}

func TestChannelsListsOnlyConfigured(t *testing.T) {
	srv, _ := newServer(t, false)
	_, out, _ := call(t, srv, "GET", "/channels", key, "")
	got, _ := out["channels"].([]any)
	if len(got) != 1 || got[0] != "console" {
		t.Fatalf("channels = %v", out)
	}
}

func TestStrictJSON(t *testing.T) {
	srv, _ := newServer(t, false)
	st, out, _ := call(t, srv, "POST", "/otp/send", key, `{"phone":"+97699112233","chanel":"console"}`)
	if st != 400 || errCode(out) != "invalid_json" {
		t.Fatalf("%d %v", st, out)
	}
}

func TestSendVerifyOverHTTP(t *testing.T) {
	srv, rec := newServer(t, true)
	st, out, _ := call(t, srv, "POST", "/otp/send", key, `{"phone":"+97699112233","channel":"console"}`)
	if st != 201 || out["status"] != "sent" || out["id"] == "" {
		t.Fatalf("send: %d %v", st, out)
	}
	st, out, hdr := call(t, srv, "POST", "/otp/send", key, `{"phone":"+97699112233","channel":"console"}`)
	if st != 429 || errCode(out) != "rate_limited" || hdr.Get("Retry-After") == "" {
		t.Fatalf("cooldown: %d %v", st, out)
	}
	st, out, _ = call(t, srv, "POST", "/otp/verify", key, `{"phone":"+97699112233","code":"000000"}`)
	if rec.last != "000000" && (st != 400 || errCode(out) != "invalid_code" || out["error"].(map[string]any)["attempts_left"] != float64(2)) {
		t.Fatalf("wrong code: %d %v", st, out)
	}
	st, out, _ = call(t, srv, "POST", "/otp/verify", key, `{"phone":"+97699112233","code":"`+rec.last+`"}`)
	if st != 200 || out["verified"] != true {
		t.Fatalf("verify: %d %v", st, out)
	}
	if st, out, _ := call(t, srv, "POST", "/otp/send", key, `{"phone":"+97699112233","channel":"telegram"}`); st != 422 || errCode(out) != "channel_not_configured" {
		t.Fatalf("unconfigured: %d %v", st, out)
	}
}
