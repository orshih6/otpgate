package otp

import (
	"context"
	"errors"
	"net/http"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/orshih6/otpgate/internal/channels"
	"github.com/orshih6/otpgate/internal/models"
	"github.com/orshih6/otpgate/internal/testsupport"
)

func TestMain(m *testing.M) { os.Exit(testsupport.Run(m)) }

// fakeChannel records the codes it was asked to send and fails on demand.
type fakeChannel struct {
	mu    sync.Mutex
	codes []string
	fail  error
}

func (*fakeChannel) Name() string     { return "fake" }
func (*fakeChannel) Configured() bool { return true }
func (f *fakeChannel) Send(_ context.Context, m channels.Message) (channels.Result, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail != nil {
		return channels.Result{}, f.fail
	}
	f.codes = append(f.codes, m.Code)
	return channels.Result{ProviderRef: "ref-" + m.ID, Response: []byte(`{"ok":true}`)}, nil
}

func (f *fakeChannel) last() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.codes[len(f.codes)-1]
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock               { return &clock{t: time.Date(2026, 10, 19, 12, 0, 0, 0, time.UTC)} }
func code(t *testing.T, err error) string {
	t.Helper()
	e, ok := AsError(err)
	if !ok {
		t.Fatalf("not a service refusal: %v", err)
	}
	return e.Code
}

func newTestService(t *testing.T, l Limits) (*Service, *fakeChannel, *clock) {
	t.Helper()
	ch := &fakeChannel{}
	clk := newClock()
	if l.TTL == 0 {
		l.TTL = 5 * time.Minute
	}
	if l.CodeLength == 0 {
		l.CodeLength = 6
	}
	if l.MaxAttempts == 0 {
		l.MaxAttempts = 3
	}
	return &Service{
		DB:       testsupport.DB(t),
		Channels: channels.NewRegistry(ch, channels.Telegram{}),
		Limits:   l,
		Pepper:   []byte("test-pepper"),
		Log:      testsupport.Logger(),
		Now:      clk.now,
	}, ch, clk
}

const phone = "+97699112233"

func send(t *testing.T, s *Service) *models.Verification {
	t.Helper()
	v, err := s.Send(context.Background(), SendInput{Phone: phone, Channel: "fake"})
	if err != nil {
		t.Fatalf("send: %v", err)
	}
	return v
}

func TestSendThenVerify(t *testing.T) {
	s, ch, _ := newTestService(t, Limits{})
	v := send(t, s)
	if v.Status != models.StatusSent || v.ProviderRef == nil {
		t.Fatalf("row = %+v", v)
	}
	if len(ch.last()) != 6 {
		t.Fatalf("code %q is not 6 digits", ch.last())
	}
	var stored models.Verification
	s.DB.First(&stored, "id = ?", v.ID)
	if stored.CodeHash == ch.last() || stored.CodeHash == "" {
		t.Fatal("the code must be stored only as a hash")
	}
	got, err := s.Verify(context.Background(), phone, ch.last())
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != models.StatusVerified || got.VerifiedAt == nil || got.Attempts != 1 {
		t.Fatalf("verified row = %+v", got)
	}
	// A code works once.
	if _, err := s.Verify(context.Background(), phone, ch.last()); code(t, err) != "no_active_code" {
		t.Fatalf("second use: %v", err)
	}
}

func TestWrongCodesLock(t *testing.T) {
	s, ch, _ := newTestService(t, Limits{MaxAttempts: 3})
	send(t, s)
	wrong := "000000"
	if ch.last() == wrong {
		wrong = "111111"
	}
	_, err := s.Verify(context.Background(), phone, wrong)
	if e, _ := AsError(err); e == nil || e.Code != "invalid_code" || *e.AttemptsLeft != 2 {
		t.Fatalf("first wrong: %v", err)
	}
	s.Verify(context.Background(), phone, wrong)
	if _, err := s.Verify(context.Background(), phone, wrong); code(t, err) != "too_many_attempts" {
		t.Fatalf("third wrong: %v", err)
	}
	// Locked: even the right code no longer works.
	if _, err := s.Verify(context.Background(), phone, ch.last()); code(t, err) != "no_active_code" {
		t.Fatalf("after lock: %v", err)
	}
}

func TestExpired(t *testing.T) {
	s, ch, clk := newTestService(t, Limits{TTL: time.Minute})
	send(t, s)
	clk.add(time.Minute)
	if _, err := s.Verify(context.Background(), phone, ch.last()); code(t, err) != "expired" {
		t.Fatalf("got %v", err)
	}
}

func TestNewCodeSupersedesOld(t *testing.T) {
	s, ch, _ := newTestService(t, Limits{})
	first := send(t, s)
	oldCode := ch.last()
	send(t, s)
	var row models.Verification
	s.DB.First(&row, "id = ?", first.ID)
	if row.Status != models.StatusSuperseded {
		t.Fatalf("old row status = %s", row.Status)
	}
	if oldCode != ch.last() {
		if _, err := s.Verify(context.Background(), phone, oldCode); code(t, err) != "invalid_code" {
			t.Fatalf("old code: %v", err)
		}
	}
	if _, err := s.Verify(context.Background(), phone, ch.last()); err != nil {
		t.Fatalf("new code: %v", err)
	}
}

func TestFailedResendKeepsOldCode(t *testing.T) {
	s, ch, _ := newTestService(t, Limits{})
	send(t, s)
	good := ch.last()
	ch.fail = &channels.SendError{Channel: "fake", Status: 500, Detail: "down"}
	if _, err := s.Send(context.Background(), SendInput{Phone: phone, Channel: "fake"}); code(t, err) != "provider_failed" {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Verify(context.Background(), phone, good); err != nil {
		t.Fatalf("the code already delivered must still work: %v", err)
	}
}

func TestUnreachable(t *testing.T) {
	s, ch, _ := newTestService(t, Limits{})
	ch.fail = &channels.SendError{Channel: "fake", Status: 400, Detail: "PHONE_NUMBER_INVALID", Unreachable: true, Response: []byte(`{"ok":false}`)}
	_, err := s.Send(context.Background(), SendInput{Phone: phone, Channel: "fake"})
	if e, _ := AsError(err); e == nil || e.Code != "recipient_unreachable" || e.Status != http.StatusUnprocessableEntity {
		t.Fatalf("got %v", err)
	}
	var row models.Verification
	s.DB.Order("created_at DESC").First(&row, "phone = ?", phone)
	if row.Status != models.StatusSendFailed || row.Error == nil || string(row.ProviderResponse) == "" {
		t.Fatalf("failed row = %+v", row)
	}
}

func TestCooldownAndFailedSendsDoNotCount(t *testing.T) {
	s, ch, clk := newTestService(t, Limits{Cooldown: time.Minute})
	ch.fail = errors.New("boom")
	s.Send(context.Background(), SendInput{Phone: phone, Channel: "fake"})
	ch.fail = nil
	send(t, s) // the failure did not start a cooldown
	clk.add(20 * time.Second)
	_, err := s.Send(context.Background(), SendInput{Phone: phone, Channel: "fake"})
	if e, _ := AsError(err); e == nil || e.Code != "rate_limited" || e.RetryAfter != 40 {
		t.Fatalf("got %v", err)
	}
	clk.add(40 * time.Second)
	send(t, s)
}

func TestHourlyAndDailyLimits(t *testing.T) {
	s, _, clk := newTestService(t, Limits{HourlyLimit: 2, DailyLimit: 3})
	send(t, s)
	clk.add(10 * time.Minute)
	send(t, s)
	clk.add(10 * time.Minute)
	_, err := s.Send(context.Background(), SendInput{Phone: phone, Channel: "fake"})
	if e, _ := AsError(err); e == nil || e.Code != "rate_limited" || e.RetryAfter != 40*60 {
		t.Fatalf("hourly: %v", err)
	}
	clk.add(41 * time.Minute)
	send(t, s)
	clk.add(2 * time.Hour)
	if _, err := s.Send(context.Background(), SendInput{Phone: phone, Channel: "fake"}); code(t, err) != "rate_limited" {
		t.Fatalf("daily: %v", err)
	}
	// Another phone is unaffected.
	if _, err := s.Send(context.Background(), SendInput{Phone: "+97688112233", Channel: "fake"}); err != nil {
		t.Fatal(err)
	}
}

func TestGlobalHourly(t *testing.T) {
	s, _, _ := newTestService(t, Limits{GlobalHourly: 1})
	send(t, s)
	if _, err := s.Send(context.Background(), SendInput{Phone: "+97688112233", Channel: "fake"}); code(t, err) != "rate_limited" {
		t.Fatalf("got %v", err)
	}
}

func TestParallelSendsRespectCooldown(t *testing.T) {
	s, ch, _ := newTestService(t, Limits{Cooldown: time.Minute})
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, errs[i] = s.Send(context.Background(), SendInput{Phone: phone, Channel: "fake"})
		}()
	}
	wg.Wait()
	ok := 0
	for _, err := range errs {
		if err == nil {
			ok++
		}
	}
	if ok != 1 || len(ch.codes) != 1 {
		t.Fatalf("%d sends succeeded, %d codes sent; want exactly 1", ok, len(ch.codes))
	}
}

func TestParallelGuessesShareTheBudget(t *testing.T) {
	s, ch, _ := newTestService(t, Limits{MaxAttempts: 3})
	send(t, s)
	wrong := "000000"
	if ch.last() == wrong {
		wrong = "111111"
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() { defer wg.Done(); s.Verify(context.Background(), phone, wrong) }()
	}
	wg.Wait()
	var row models.Verification
	s.DB.Order("created_at DESC").First(&row, "phone = ?", phone)
	if row.Attempts != 3 || row.Status != models.StatusLocked {
		t.Fatalf("attempts = %d status = %s; want 3 locked", row.Attempts, row.Status)
	}
}

func TestInputValidation(t *testing.T) {
	s, _, _ := newTestService(t, Limits{})
	ctx := context.Background()
	for _, tc := range []struct {
		in   SendInput
		want string
	}{
		{SendInput{Phone: "99112233", Channel: "fake"}, "invalid_phone"},
		{SendInput{Phone: phone, Channel: "pigeon"}, "unknown_channel"},
		{SendInput{Phone: phone, Channel: "telegram"}, "channel_not_configured"},
		{SendInput{Phone: phone, Channel: "fake", Locale: "english please"}, "invalid_locale"},
	} {
		if _, err := s.Send(ctx, tc.in); code(t, err) != tc.want {
			t.Errorf("%+v: got %v, want %s", tc.in, err, tc.want)
		}
	}
	if _, err := s.Verify(ctx, phone, "12ab"); code(t, err) != "invalid_code" {
		t.Errorf("bad code form: %v", err)
	}
	if _, err := s.Verify(ctx, phone, "123456"); code(t, err) != "no_active_code" {
		t.Errorf("nothing sent: %v", err)
	}
}

func TestLookup(t *testing.T) {
	s, _, clk := newTestService(t, Limits{})
	first := send(t, s)
	clk.add(time.Minute)
	send(t, s)
	rows, err := s.Lookup(context.Background(), phone, 10)
	if err != nil || len(rows) != 2 || rows[1].ID != first.ID {
		t.Fatalf("by phone: %v %d", err, len(rows))
	}
	rows, _ = s.Lookup(context.Background(), first.ID.String(), 10)
	if len(rows) != 1 {
		t.Fatalf("by id: %d", len(rows))
	}
	rows, _ = s.Lookup(context.Background(), uuid.NewString(), 10)
	if len(rows) != 0 {
		t.Fatal("unknown id should find nothing")
	}
}
