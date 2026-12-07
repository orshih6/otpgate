// Package config reads every runtime knob from the environment, so the binary
// stays deployable without config files.
package config

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds the service configuration.
type Config struct {
	Env      string
	LogLevel string
	LogJSON  bool
	HTTP     HTTPConfig
	Database DatabaseConfig
	Security SecurityConfig
	OTP      OTPConfig
	Channels ChannelsConfig
}

type HTTPConfig struct {
	Addr            string
	ReadTimeout     time.Duration
	WriteTimeout    time.Duration
	IdleTimeout     time.Duration
	ShutdownTimeout time.Duration
}

type DatabaseConfig struct {
	DSN             string
	MaxOpenConns    int
	MaxIdleConns    int
	ConnMaxLifetime time.Duration
	LogQueries      bool
}

type SecurityConfig struct {
	// APIKeys are the keys a caller may send in X-API-Key. One deployment has
	// one owner, so keys live in the environment rather than in a table;
	// rotate by listing the new key next to the old one, then dropping the old.
	APIKeys []string
	// CodePepper keys the HMAC that codes are stored under. A database dump
	// without it cannot be brute-forced back into live codes.
	CodePepper string
}

// OTPConfig is the code's lifetime and every limit on sending and guessing.
// A zero limit is off.
type OTPConfig struct {
	TTL          time.Duration
	CodeLength   int
	MaxAttempts  int
	Cooldown     time.Duration
	HourlyLimit  int
	DailyLimit   int
	GlobalHourly int
}

// ChannelsConfig holds each provider's credentials. A channel whose required
// fields are empty is simply not offered.
type ChannelsConfig struct {
	Timeout time.Duration

	WhatsAppToken         string
	WhatsAppPhoneNumberID string
	WhatsAppTemplate      string
	WhatsAppLanguage      string
	WhatsAppAPIVersion    string
	WhatsAppBaseURL       string

	TelegramToken          string
	TelegramSenderUsername string
	TelegramBaseURL        string

	InfobipBaseURL string
	InfobipAPIKey  string
	ViberSender    string

	WebhookURL    string
	WebhookSecret string

	// Console prints codes to the log instead of sending them. Never offered
	// in production, whatever this says.
	Console bool
}

// Load reads configuration from the environment, applying defaults.
func Load() *Config {
	cfg := &Config{
		Env:      env("APP_ENV", "development"),
		LogLevel: env("LOG_LEVEL", "info"),
		LogJSON:  envBool("LOG_JSON", false),
		HTTP: HTTPConfig{
			Addr:            env("HTTP_ADDR", ":8080"),
			ReadTimeout:     envDuration("HTTP_READ_TIMEOUT", 15*time.Second),
			WriteTimeout:    envDuration("HTTP_WRITE_TIMEOUT", 30*time.Second),
			IdleTimeout:     envDuration("HTTP_IDLE_TIMEOUT", 60*time.Second),
			ShutdownTimeout: envDuration("HTTP_SHUTDOWN_TIMEOUT", 20*time.Second),
		},
		Database: LoadDatabase(),
		Security: SecurityConfig{
			APIKeys:    envList("API_KEYS"),
			CodePepper: env("CODE_PEPPER", ""),
		},
		OTP: OTPConfig{
			TTL:          envDuration("OTP_TTL", 5*time.Minute),
			CodeLength:   envInt("OTP_CODE_LENGTH", 6),
			MaxAttempts:  envInt("OTP_MAX_ATTEMPTS", 5),
			Cooldown:     envDuration("SEND_COOLDOWN", 60*time.Second),
			HourlyLimit:  envInt("SEND_HOURLY_LIMIT", 5),
			DailyLimit:   envInt("SEND_DAILY_LIMIT", 10),
			GlobalHourly: envInt("SEND_GLOBAL_HOURLY_LIMIT", 0),
		},
		Channels: ChannelsConfig{
			Timeout: envDuration("CHANNEL_TIMEOUT", 15*time.Second),

			WhatsAppToken:         env("WHATSAPP_TOKEN", ""),
			WhatsAppPhoneNumberID: env("WHATSAPP_PHONE_NUMBER_ID", ""),
			WhatsAppTemplate:      env("WHATSAPP_TEMPLATE", ""),
			WhatsAppLanguage:      env("WHATSAPP_LANGUAGE", "en_US"),
			WhatsAppAPIVersion:    env("WHATSAPP_API_VERSION", "v23.0"),
			WhatsAppBaseURL:       env("WHATSAPP_BASE_URL", "https://graph.facebook.com"),

			TelegramToken:          env("TELEGRAM_GATEWAY_TOKEN", ""),
			TelegramSenderUsername: env("TELEGRAM_SENDER_USERNAME", ""),
			TelegramBaseURL:        env("TELEGRAM_GATEWAY_BASE_URL", "https://gatewayapi.telegram.org"),

			InfobipBaseURL: env("INFOBIP_BASE_URL", ""),
			InfobipAPIKey:  env("INFOBIP_API_KEY", ""),
			ViberSender:    env("VIBER_SENDER", ""),

			WebhookURL:    env("WEBHOOK_URL", ""),
			WebhookSecret: env("WEBHOOK_SECRET", ""),

			Console: envBool("CONSOLE_CHANNEL", false),
		},
	}
	return cfg
}

// IsProduction switches on production behaviour: no console channel, and a
// refusal to start without a pepper.
func (c *Config) IsProduction() bool { return c.Env == "production" }

// LoadDatabase reads only the database settings, so CLI subcommands need
// nothing but DATABASE_URL.
func LoadDatabase() DatabaseConfig {
	return DatabaseConfig{
		DSN:             env("DATABASE_URL", "postgres://postgres:postgres@localhost:5435/otpgate?sslmode=disable"),
		MaxOpenConns:    envInt("DATABASE_MAX_OPEN_CONNS", 20),
		MaxIdleConns:    envInt("DATABASE_MAX_IDLE_CONNS", 5),
		ConnMaxLifetime: envDuration("DATABASE_CONN_MAX_LIFETIME", time.Hour),
		LogQueries:      envBool("DATABASE_LOG_QUERIES", false),
	}
}

func env(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v, err := strconv.Atoi(env(key, "")); err == nil {
		return v
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	if v, err := strconv.ParseBool(env(key, "")); err == nil {
		return v
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	if v, err := time.ParseDuration(env(key, "")); err == nil {
		return v
	}
	return fallback
}

func envList(key string) []string {
	var out []string
	for _, part := range strings.Split(env(key, ""), ",") {
		if p := strings.TrimSpace(part); p != "" {
			out = append(out, p)
		}
	}
	return out
}
