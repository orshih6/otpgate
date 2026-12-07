package client_test

import (
	"context"
	"errors"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/orshih6/otpgate/client"
	"github.com/orshih6/otpgate/internal/api"
	"github.com/orshih6/otpgate/internal/channels"
	"github.com/orshih6/otpgate/internal/otp"
	"github.com/orshih6/otpgate/internal/testsupport"
)

func TestMain(m *testing.M) { os.Exit(testsupport.Run(m)) }

type inbox struct {
	mu   sync.Mutex
	code string
}

func (*inbox) Name() string     { return "console" }
func (*inbox) Configured() bool { return true }
func (i *inbox) Send(_ context.Context, m channels.Message) (channels.Result, error) {
	i.mu.Lock()
	defer i.mu.Unlock()
	i.code = m.Code
	return channels.Result{}, nil
}

// TestContract drives the client against the real router, so its own copy of
// the wire types cannot drift from the server's.
func TestContract(t *testing.T) {
	box := &inbox{}
	svc := &otp.Service{
		DB:       testsupport.DB(t),
		Channels: channels.NewRegistry(box),
		Limits:   otp.Limits{TTL: 5 * time.Minute, CodeLength: 6, MaxAttempts: 3, Cooldown: time.Minute},
		Pepper:   []byte("p"),
		Log:      testsupport.Logger(),
	}
	srv := httptest.NewServer(api.NewHandler(svc, []string{"k"}, 10*time.Second, testsupport.Logger()).Routes())
	defer srv.Close()
	c := client.New(srv.URL, "k")
	ctx := context.Background()

	chs, err := c.Channels(ctx)
	if err != nil || len(chs) != 1 || chs[0] != "console" {
		t.Fatalf("channels: %v %v", chs, err)
	}
	sent, err := c.Send(ctx, client.SendRequest{Phone: "+97699112233", Channel: "console", Locale: "mn"})
	if err != nil || sent.ID == "" || sent.Status != "sent" || !sent.ResendAfter.After(time.Now().Add(50*time.Second)) {
		t.Fatalf("send: %+v %v", sent, err)
	}
	_, err = c.Send(ctx, client.SendRequest{Phone: "+97699112233", Channel: "console"})
	var apiErr *client.Error
	if !errors.As(err, &apiErr) || apiErr.Code != "rate_limited" || apiErr.RetryAfter <= 0 || apiErr.Status != 429 {
		t.Fatalf("rate limit: %v", err)
	}
	wrong := "000000"
	if box.code == wrong {
		wrong = "111111"
	}
	_, err = c.Verify(ctx, client.VerifyRequest{Phone: "+97699112233", Code: wrong})
	if !errors.As(err, &apiErr) || apiErr.Code != "invalid_code" || apiErr.AttemptsLeft == nil || *apiErr.AttemptsLeft != 2 {
		t.Fatalf("wrong code: %v", err)
	}
	ok, err := c.Verify(ctx, client.VerifyRequest{Phone: "+97699112233", Code: box.code})
	if err != nil || !ok.Verified || ok.ID != sent.ID || ok.VerifiedAt.IsZero() {
		t.Fatalf("verify: %+v %v", ok, err)
	}
	_, err = client.New(srv.URL, "bad").Channels(ctx)
	if !errors.As(err, &apiErr) || apiErr.Status != 401 {
		t.Fatalf("bad key: %v", err)
	}
}
