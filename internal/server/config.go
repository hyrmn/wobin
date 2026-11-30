package server

import (
	"os"
	"strconv"
	"time"
)

// Config holds runtime configuration, sourced from environment variables.
type Config struct {
	Addr             string        // HTTP listen address (default ":8080")
	DBPath           string        // SQLite file (default "wobin.db")
	BaseURL          string        // external base URL, used for links/cookies
	RegistrationOpen bool          // allow new signups (default true)
	CookieSecure     bool          // mark session/CSRF cookies Secure (default true)
	DevAuthBypass    bool          // development only: every request is a fake user
	SessionLifetime  time.Duration // session cookie lifetime (default 720h)
}

// ConfigFromEnv reads Config from the environment, applying defaults.
func ConfigFromEnv() Config {
	return Config{
		Addr:             envOr("WOBIN_ADDR", ":8080"),
		DBPath:           envOr("WOBIN_DB_PATH", "wobin.db"),
		BaseURL:          os.Getenv("WOBIN_BASE_URL"),
		RegistrationOpen: envBool("WOBIN_REGISTRATION", true),
		CookieSecure:     envBool("WOBIN_COOKIE_SECURE", true),
		DevAuthBypass:    envBool("WOBIN_DEV_AUTH_BYPASS", false),
		SessionLifetime:  720 * time.Hour,
	}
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
