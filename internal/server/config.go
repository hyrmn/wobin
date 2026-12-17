package server

import (
	"log/slog"
	"os"
	"strconv"
	"time"
)

// Config holds runtime configuration, sourced from environment variables.
type Config struct {
	Addr             string         // HTTP listen address (default ":8080")
	DBPath           string         // SQLite file (default "wobin.db")
	BaseURL          string         // external base URL, used for links/cookies
	RegistrationOpen bool           // allow new signups (default CLOSED)
	CookieSecure     bool           // mark session/CSRF cookies Secure (default true)
	DevAuthBypass    bool           // development only: every request is a fake user
	TrustProxy       bool           // trust X-Forwarded-For for the login throttle IP (only behind a trusted proxy like Caddy)
	SessionLifetime  time.Duration  // session cookie lifetime (default 720h)
	Location         *time.Location // wall-clock zone for date/today/month math
}

// ConfigFromEnv reads Config from the environment, applying defaults.
// Registration is closed unless WOBIN_REGISTRATION is explicitly true —
// the door is opened during onboarding, then shut.
func ConfigFromEnv() Config {
	return Config{
		Addr:             envOr("WOBIN_ADDR", ":8080"),
		DBPath:           envOr("WOBIN_DB_PATH", "wobin.db"),
		BaseURL:          os.Getenv("WOBIN_BASE_URL"),
		RegistrationOpen: envBool("WOBIN_REGISTRATION", false),
		CookieSecure:     envBool("WOBIN_COOKIE_SECURE", true),
		DevAuthBypass:    envBool("WOBIN_DEV_AUTH_BYPASS", false),
		TrustProxy:       envBool("WOBIN_TRUST_PROXY", false),
		SessionLifetime:  720 * time.Hour,
		Location:         loadLocation(envOr("WOBIN_TZ", "Europe/Berlin")),
	}
}

// loadLocation resolves a timezone name, falling back to UTC with a warning
// (the server keeps working, dates are just computed in UTC).
func loadLocation(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		slog.Warn("unknown timezone, falling back to UTC", "tz", name)
		return time.UTC
	}
	return loc
}

func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return def
	}
	return b
}
