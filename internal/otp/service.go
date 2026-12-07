// Package otp is the core: it mints a code, sends it through a channel, and
// checks it. Every rule about codes lives here, so the HTTP API and the CLI
// enforce the same ones.
package otp

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"net/http"
	"time"

	"github.com/google/uuid"
	"gorm.io/datatypes"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/orshih6/otpgate/internal/channels"
	"github.com/orshih6/otpgate/internal/models"
)

// Limits are the code's lifetime and every cap on sending and guessing. A
// zero cap is off.
type Limits struct {
	TTL          time.Duration
	CodeLength   int
	MaxAttempts  int
	Cooldown     time.Duration
	HourlyLimit  int
	DailyLimit   int
	GlobalHourly int
}

// Service sends and verifies codes.
type Service struct {
	DB       *gorm.DB
	Channels *channels.Registry
	Limits   Limits
	Pepper   []byte
	Log      *slog.Logger
	// Now is the clock. Tests replace it; nothing here calls time.Now.
	Now func() time.Time
}

func (s *Service) now() time.Time {
	t := time.Now
	if s.Now != nil {
		t = s.Now
	}
	// Postgres keeps microseconds; truncating here keeps a value read back
	// equal to the one written.
	return t().UTC().Truncate(time.Microsecond)
}

// SendInput is one request for a code.
type SendInput struct {
	Phone   string
	Channel string
	Locale  string
}

// Send mints a code and delivers it.
//
// Reserve, then call: the limits are checked and a pending row inserted under
// a per-phone advisory lock, the transaction commits, and only then is the
// provider called — a lock is never held across a network call. The row is
// then settled as sent or send_failed. A failed send stops counting against
// the limits, so a broken provider cannot lock a person out.
func (s *Service) Send(ctx context.Context, in SendInput) (*models.Verification, error) {
	if !ValidPhone(in.Phone) {
		return nil, errInvalidPhone
	}
	if in.Locale != "" && !localeRe.MatchString(in.Locale) {
		return nil, errInvalidLocale
	}
	ch, ok := s.Channels.Get(in.Channel)
	if !ok {
		return nil, unknownChannel(in.Channel)
	}
	if !ch.Configured() {
		return nil, channelNotConfigured(in.Channel)
	}

	code, err := newCode(s.Limits.CodeLength)
	if err != nil {
		return nil, fmt.Errorf("otp: generate code: %w", err)
	}
	now := s.now()
	v := &models.Verification{
		ID:          uuid.New(),
		Phone:       in.Phone,
		Channel:     in.Channel,
		Locale:      in.Locale,
		Status:      models.StatusPending,
		MaxAttempts: s.Limits.MaxAttempts,
		ExpiresAt:   now.Add(s.Limits.TTL),
		CreatedAt:   now,
	}
	v.CodeHash = hashCode(s.Pepper, v.ID, code)

	err = s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtextextended(?, 0))", in.Phone).Error; err != nil {
			return err
		}
		if err := s.checkLimits(tx, in.Phone, now); err != nil {
			return err
		}
		return tx.Create(v).Error
	})
	if err != nil {
		return nil, err
	}

	res, sendErr := ch.Send(ctx, channels.Message{
		ID: v.ID.String(), To: in.Phone, Code: code, TTL: s.Limits.TTL, Locale: in.Locale,
	})
	if sendErr != nil {
		return nil, s.settleFailed(ctx, v, sendErr)
	}
	return v, s.settleSent(ctx, v, res)
}

func (s *Service) settleSent(ctx context.Context, v *models.Verification, res channels.Result) error {
	sent := s.now()
	v.Status, v.SentAt = models.StatusSent, &sent
	if res.ProviderRef != "" {
		v.ProviderRef = &res.ProviderRef
	}
	if len(res.Response) > 0 {
		v.ProviderResponse = datatypes.JSON(res.Response)
	}
	return s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(v).Select("status", "sent_at", "provider_ref", "provider_response").Updates(v).Error; err != nil {
			return err
		}
		// One live code per phone, and only once the new one is on its way: a
		// failed resend must not kill the code the person already has.
		return tx.Model(&models.Verification{}).
			Where("phone = ? AND id <> ? AND status IN ?", v.Phone, v.ID, []string{models.StatusPending, models.StatusSent}).
			Update("status", models.StatusSuperseded).Error
	})
}

func (s *Service) settleFailed(ctx context.Context, v *models.Verification, sendErr error) error {
	detail := sendErr.Error()
	v.Status, v.Error = models.StatusSendFailed, &detail
	var se *channels.SendError
	if errors.As(sendErr, &se) && len(se.Response) > 0 {
		v.ProviderResponse = datatypes.JSON(se.Response)
	}
	// Settled with a fresh context: the request may be gone, and a row left
	// pending would keep counting against the person's limits.
	settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := s.DB.WithContext(settleCtx).Model(v).Select("status", "error", "provider_response").Updates(v).Error; err != nil {
		s.Log.Error("could not record a failed send", "id", v.ID, "error", err)
	}
	s.Log.Warn("send failed", "id", v.ID, "channel", v.Channel, "phone", v.Phone, "error", detail)
	if errors.Is(sendErr, channels.ErrUnreachable) {
		return refuse(http.StatusUnprocessableEntity, "recipient_unreachable", "this number cannot receive codes on "+v.Channel)
	}
	return refuse(http.StatusBadGateway, "provider_failed", v.Channel+" did not accept the message; try again or use another channel")
}

type window struct {
	HourCount  int64
	HourOldest *time.Time
	DayCount   int64
	DayOldest  *time.Time
	Newest     *time.Time
}

// checkLimits runs inside the per-phone lock. Every row except a failed send
// counts: a code that was sent cost money whether or not it was used.
func (s *Service) checkLimits(tx *gorm.DB, phone string, now time.Time) error {
	hour, day := now.Add(-time.Hour), now.Add(-24*time.Hour)
	var w window
	err := tx.Raw(`
		SELECT count(*) FILTER (WHERE created_at >= ?) AS hour_count,
		       min(created_at) FILTER (WHERE created_at >= ?) AS hour_oldest,
		       count(*) AS day_count,
		       min(created_at) AS day_oldest,
		       max(created_at) AS newest
		  FROM verifications
		 WHERE phone = ? AND status <> ? AND created_at >= ?`,
		hour, hour, phone, models.StatusSendFailed, day).Scan(&w).Error
	if err != nil {
		return err
	}
	l := s.Limits
	if l.Cooldown > 0 && w.Newest != nil && now.Before(w.Newest.Add(l.Cooldown)) {
		return rateLimited("cooldown", seconds(w.Newest.Add(l.Cooldown).Sub(now)))
	}
	if l.HourlyLimit > 0 && w.HourCount >= int64(l.HourlyLimit) && w.HourOldest != nil {
		return rateLimited("hourly", seconds(w.HourOldest.Add(time.Hour).Sub(now)))
	}
	if l.DailyLimit > 0 && w.DayCount >= int64(l.DailyLimit) && w.DayOldest != nil {
		return rateLimited("daily", seconds(w.DayOldest.Add(24*time.Hour).Sub(now)))
	}
	if l.GlobalHourly > 0 {
		var g struct {
			Count  int64
			Oldest *time.Time
		}
		err := tx.Raw(`SELECT count(*) AS count, min(created_at) AS oldest FROM verifications
		                WHERE status <> ? AND created_at >= ?`, models.StatusSendFailed, hour).Scan(&g).Error
		if err != nil {
			return err
		}
		if g.Count >= int64(l.GlobalHourly) && g.Oldest != nil {
			return rateLimited("service-wide hourly", seconds(g.Oldest.Add(time.Hour).Sub(now)))
		}
	}
	return nil
}

func seconds(d time.Duration) int {
	return max(1, int(math.Ceil(d.Seconds())))
}

// Verify checks a code against the phone's newest live one.
//
// The attempt is counted under a row lock BEFORE the comparison, and committed
// whatever the answer, so parallel guesses cannot share one attempt.
func (s *Service) Verify(ctx context.Context, phone, code string) (*models.Verification, error) {
	if !ValidPhone(phone) {
		return nil, errInvalidPhone
	}
	if !codeRe.MatchString(code) {
		return nil, errInvalidCodeForm
	}
	var (
		v       models.Verification
		outcome error
	)
	err := s.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("phone = ? AND status IN ?", phone, []string{models.StatusPending, models.StatusSent}).
			Order("created_at DESC").First(&v).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			outcome = errNoActiveCode
			return nil
		}
		if err != nil {
			return err
		}
		now := s.now()
		if !now.Before(v.ExpiresAt) {
			outcome = errExpired
			return nil
		}
		v.Attempts++
		cols := []string{"attempts"}
		switch {
		case codeMatches(s.Pepper, v.ID, code, v.CodeHash):
			v.Status, v.VerifiedAt = models.StatusVerified, &now
			cols = append(cols, "status", "verified_at")
		case v.Attempts >= v.MaxAttempts:
			v.Status = models.StatusLocked
			cols = append(cols, "status")
			outcome = errTooManyAttempts
		default:
			outcome = wrongCode(v.MaxAttempts - v.Attempts)
		}
		return tx.Model(&v).Select(cols).Updates(&v).Error
	})
	if err != nil {
		return nil, err
	}
	if outcome != nil {
		return nil, outcome
	}
	return &v, nil
}

// Lookup lists the newest rows for a phone, or the one row with that id. It
// is read-only and backs `otpgate lookup`.
func (s *Service) Lookup(ctx context.Context, phoneOrID string, limit int) ([]models.Verification, error) {
	q := s.DB.WithContext(ctx).Order("created_at DESC").Limit(limit)
	if id, err := uuid.Parse(phoneOrID); err == nil {
		q = q.Where("id = ?", id)
	} else {
		q = q.Where("phone = ?", phoneOrID)
	}
	var rows []models.Verification
	return rows, q.Find(&rows).Error
}
