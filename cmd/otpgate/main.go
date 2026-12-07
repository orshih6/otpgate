// Command otpgate sends one-time codes to phones over WhatsApp, Telegram,
// Viber or your own webhook, and verifies them.
//
//	otpgate serve                                       the HTTP API
//	otpgate migrate [up|down|status]                    apply (or roll back one) SQL migration
//	otpgate send --phone +976… --channel telegram [--locale mn] --send
//	otpgate lookup <phone|id> [--limit 20]              read-only: what was sent, and what happened
//	otpgate channels                                    which channels this environment can send on
//	otpgate version
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"gorm.io/gorm"

	"github.com/orshih6/otpgate/internal/api"
	"github.com/orshih6/otpgate/internal/channels"
	"github.com/orshih6/otpgate/internal/config"
	"github.com/orshih6/otpgate/internal/database"
	"github.com/orshih6/otpgate/internal/otp"
)

var version = "dev"

// devPepper keeps local codes verifiable across restarts. Production refuses
// to start without CODE_PEPPER.
const devPepper = "insecure-development-pepper-do-not-use"

func main() {
	time.Local = time.UTC
	cmd := "serve"
	args := os.Args[1:]
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "migrate":
		err = migrate(args)
	case "send":
		err = sendCmd(args)
	case "lookup":
		err = lookupCmd(args)
	case "channels":
		err = channelsCmd()
	case "version", "--version", "-v":
		fmt.Println(version)
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q (serve, migrate, send, lookup, channels, version)\n", cmd)
		os.Exit(2)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func newLogger(cfg *config.Config) *slog.Logger {
	var level slog.Level
	switch strings.ToLower(cfg.LogLevel) {
	case "debug":
		level = slog.LevelDebug
	case "warn":
		level = slog.LevelWarn
	case "error":
		level = slog.LevelError
	}
	opts := &slog.HandlerOptions{Level: level}
	if cfg.LogJSON {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

// newRegistry lists the channels in the order apps should offer them. Console
// is never registered in production.
func newRegistry(cfg *config.Config, log *slog.Logger) *channels.Registry {
	c := cfg.Channels
	client := &http.Client{Timeout: c.Timeout}
	chs := []channels.Channel{
		channels.WhatsApp{
			Token: c.WhatsAppToken, PhoneNumberID: c.WhatsAppPhoneNumberID, Template: c.WhatsAppTemplate,
			Language: c.WhatsAppLanguage, APIVersion: c.WhatsAppAPIVersion, BaseURL: c.WhatsAppBaseURL, HTTP: client,
		},
		channels.Telegram{Token: c.TelegramToken, SenderUsername: c.TelegramSenderUsername, BaseURL: c.TelegramBaseURL, HTTP: client},
		channels.Viber{BaseURL: c.InfobipBaseURL, APIKey: c.InfobipAPIKey, Sender: c.ViberSender, HTTP: client},
		channels.Webhook{URL: c.WebhookURL, Secret: c.WebhookSecret, HTTP: client},
	}
	if c.Console && !cfg.IsProduction() {
		chs = append(chs, channels.Console{Log: log})
	}
	return channels.NewRegistry(chs...)
}

func newService(cfg *config.Config, db *gorm.DB, log *slog.Logger) *otp.Service {
	pepper := cfg.Security.CodePepper
	if pepper == "" {
		pepper = devPepper
	}
	o := cfg.OTP
	return &otp.Service{
		DB:       db,
		Channels: newRegistry(cfg, log),
		Pepper:   []byte(pepper),
		Log:      log,
		Limits: otp.Limits{
			TTL: o.TTL, CodeLength: o.CodeLength, MaxAttempts: o.MaxAttempts, Cooldown: o.Cooldown,
			HourlyLimit: o.HourlyLimit, DailyLimit: o.DailyLimit, GlobalHourly: o.GlobalHourly,
		},
	}
}

// checkConfig fails fast, before touching the database, on settings the
// service cannot run safely without.
func checkConfig(cfg *config.Config) error {
	var problems []string
	if len(cfg.Security.APIKeys) == 0 {
		problems = append(problems, "API_KEYS is empty (callers authenticate with X-API-Key; `openssl rand -hex 32`)")
	}
	if cfg.IsProduction() && len(cfg.Security.CodePepper) < 32 {
		problems = append(problems, "CODE_PEPPER must be 32+ characters in production (`openssl rand -hex 32`)")
	}
	if cfg.OTP.CodeLength < 4 || cfg.OTP.CodeLength > 8 {
		problems = append(problems, "OTP_CODE_LENGTH must be 4-8 (Telegram's bounds)")
	}
	if cfg.OTP.MaxAttempts < 1 {
		problems = append(problems, "OTP_MAX_ATTEMPTS must be at least 1")
	}
	if cfg.OTP.TTL < 30*time.Second || cfg.OTP.TTL > time.Hour {
		problems = append(problems, "OTP_TTL must be between 30s and 1h")
	}
	if len(problems) > 0 {
		return errors.New("refusing to start: " + strings.Join(problems, "; "))
	}
	return nil
}

func serve() error {
	cfg := config.Load()
	log := newLogger(cfg)
	if err := checkConfig(cfg); err != nil {
		return err
	}
	if cfg.Security.CodePepper == "" {
		log.Warn("CODE_PEPPER not set: using an insecure development pepper")
	}
	db, err := database.Open(cfg.Database, log)
	if err != nil {
		return err
	}
	defer database.Close(db)

	svc := newService(cfg, db, log)
	offered := svc.Channels.Configured()
	if len(offered) == 0 {
		log.Warn("no channel is configured: every send will answer channel_not_configured")
	}
	h := api.NewHandler(svc, cfg.Security.APIKeys, cfg.HTTP.WriteTimeout, log)
	srv := &http.Server{
		Addr: cfg.HTTP.Addr, Handler: h.Routes(),
		ReadTimeout: cfg.HTTP.ReadTimeout, WriteTimeout: cfg.HTTP.WriteTimeout, IdleTimeout: cfg.HTTP.IdleTimeout,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errc := make(chan error, 1)
	go func() {
		log.Info("otpgate listening", "addr", cfg.HTTP.Addr, "version", version, "env", cfg.Env, "channels", offered)
		errc <- srv.ListenAndServe()
	}()
	select {
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	case <-ctx.Done():
	}
	shutdown, cancel := context.WithTimeout(context.Background(), cfg.HTTP.ShutdownTimeout)
	defer cancel()
	return srv.Shutdown(shutdown)
}

// openForCLI connects and says which database it reached, so a lookup that
// finds nothing on the wrong database cannot pass for "nothing there".
func openForCLI(cfg *config.Config, log *slog.Logger) (*gorm.DB, error) {
	db, err := database.Open(cfg.Database, log)
	if err != nil {
		return nil, err
	}
	name, err := database.CurrentDatabase(db)
	if err != nil {
		database.Close(db)
		return nil, err
	}
	fmt.Printf("[otpgate] database: %s\n", name)
	return db, nil
}

func migrate(args []string) error {
	dir := "up"
	if len(args) > 0 {
		dir = args[0]
	}
	cfg := config.Load()
	log := newLogger(cfg)
	db, err := openForCLI(cfg, log)
	if err != nil {
		return err
	}
	defer database.Close(db)
	switch dir {
	case "up":
		if err := database.Migrate(db); err != nil {
			return err
		}
		fmt.Println("[otpgate] migrations applied")
	case "down":
		if err := database.MigrateDown(db); err != nil {
			return err
		}
		fmt.Println("[otpgate] rolled back one migration")
	case "status":
		lines, err := database.MigrationStatus(db)
		if err != nil {
			return err
		}
		for _, l := range lines {
			fmt.Println(l)
		}
	default:
		return fmt.Errorf("migrate: unknown direction %q (up, down, status)", dir)
	}
	return nil
}

// sendCmd sends a real code through a real provider, which costs money and
// reaches a real phone — so it refuses without --send, wherever it points.
func sendCmd(args []string) error {
	fs := flag.NewFlagSet("send", flag.ContinueOnError)
	phone := fs.String("phone", "", "E.164 phone number, e.g. +97699112233")
	channel := fs.String("channel", "", "whatsapp | telegram | viber | webhook | console")
	locale := fs.String("locale", "", "optional, e.g. mn or en")
	really := fs.Bool("send", false, "actually send (it transmits and may cost money)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if *phone == "" || *channel == "" {
		return errors.New("send: --phone and --channel are required")
	}
	if !*really {
		fmt.Printf("[otpgate] would send a code to %s via %s; add --send to do it\n", *phone, *channel)
		return nil
	}
	cfg := config.Load()
	log := newLogger(cfg)
	db, err := openForCLI(cfg, log)
	if err != nil {
		return err
	}
	defer database.Close(db)
	v, err := newService(cfg, db, log).Send(context.Background(), otp.SendInput{Phone: *phone, Channel: *channel, Locale: *locale})
	if err != nil {
		return err
	}
	fmt.Printf("[otpgate] sent id=%s via %s, expires %s\n", v.ID, v.Channel, v.ExpiresAt.Format(time.RFC3339))
	return nil
}

func lookupCmd(args []string) error {
	fs := flag.NewFlagSet("lookup", flag.ContinueOnError)
	limit := fs.Int("limit", 20, "rows to show, newest first")
	if err := fs.Parse(reorder(args)); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("lookup: give one phone number or verification id")
	}
	query := fs.Arg(0)
	cfg := config.Load()
	log := newLogger(cfg)
	db, err := openForCLI(cfg, log)
	if err != nil {
		return err
	}
	defer database.Close(db)
	rows, err := newService(cfg, db, log).Lookup(context.Background(), query, *limit)
	if err != nil {
		return err
	}
	fmt.Printf("[otpgate] %d verification(s) for %s\n", len(rows), query)
	now := time.Now().UTC()
	for _, v := range rows {
		state := v.Status
		if (v.Status == "sent" || v.Status == "pending") && !now.Before(v.ExpiresAt) {
			state += " (expired)"
		}
		line := fmt.Sprintf("%s  %s  %-9s %-20s attempts %d/%d  id=%s",
			v.CreatedAt.Format("2006-01-02 15:04:05"), v.Phone, v.Channel, state, v.Attempts, v.MaxAttempts, v.ID)
		if v.ProviderRef != nil {
			line += "  ref=" + *v.ProviderRef
		}
		if v.Error != nil {
			line += "  error=" + *v.Error
		}
		fmt.Println(line)
	}
	return nil
}

func channelsCmd() error {
	cfg := config.Load()
	log := newLogger(cfg)
	names := newRegistry(cfg, log).Configured()
	fmt.Printf("[otpgate] %d channel(s) configured: %s\n", len(names), strings.Join(names, ", "))
	return nil
}

// reorder moves flags in front of positionals, so `lookup +976… --limit 5`
// works as well as `lookup --limit 5 +976…`.
func reorder(args []string) []string {
	var flags, rest []string
	for i := 0; i < len(args); i++ {
		if strings.HasPrefix(args[i], "-") {
			flags = append(flags, args[i])
			if !strings.Contains(args[i], "=") && i+1 < len(args) {
				flags = append(flags, args[i+1])
				i++
			}
			continue
		}
		rest = append(rest, args[i])
	}
	return append(flags, rest...)
}
