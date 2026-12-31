// Package config reads the service settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config holds all runtime settings.
type Config struct {
	Addr         string            // PAYHOOK_ADDR, default ":8080"
	DatabaseURL  string            // PAYHOOK_DATABASE_URL, required
	Secrets      map[string][]byte // PAYHOOK_SECRETS, required: "paybox=secret1,acme=secret2"
	Workers      int               // PAYHOOK_WORKERS, default 4
	PollInterval time.Duration     // PAYHOOK_POLL_INTERVAL, default 500ms
	MaxAttempts  int               // PAYHOOK_MAX_ATTEMPTS, default 8
	RetryBase    time.Duration     // PAYHOOK_RETRY_BASE, default 1s
	RetryMax     time.Duration     // PAYHOOK_RETRY_MAX, default 5m
}

// FromEnv builds a Config from the environment.
func FromEnv() (Config, error) {
	c := Config{
		Addr:        getenv("PAYHOOK_ADDR", ":8080"),
		DatabaseURL: os.Getenv("PAYHOOK_DATABASE_URL"),
	}
	var errs []error
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("PAYHOOK_DATABASE_URL is required"))
	}

	secrets, err := parseSecrets(os.Getenv("PAYHOOK_SECRETS"))
	if err != nil {
		errs = append(errs, err)
	}
	c.Secrets = secrets

	c.Workers, err = intEnv("PAYHOOK_WORKERS", 4)
	errs = append(errs, err)
	c.MaxAttempts, err = intEnv("PAYHOOK_MAX_ATTEMPTS", 8)
	errs = append(errs, err)
	c.PollInterval, err = durationEnv("PAYHOOK_POLL_INTERVAL", 500*time.Millisecond)
	errs = append(errs, err)
	c.RetryBase, err = durationEnv("PAYHOOK_RETRY_BASE", time.Second)
	errs = append(errs, err)
	c.RetryMax, err = durationEnv("PAYHOOK_RETRY_MAX", 5*time.Minute)
	errs = append(errs, err)

	return c, errors.Join(errs...)
}

func parseSecrets(s string) (map[string][]byte, error) {
	if s == "" {
		return nil, errors.New(`PAYHOOK_SECRETS is required, e.g. "paybox=secret1,acme=secret2"`)
	}
	out := map[string][]byte{}
	for _, pair := range strings.Split(s, ",") {
		name, secret, ok := strings.Cut(strings.TrimSpace(pair), "=")
		if !ok || name == "" || secret == "" {
			return nil, fmt.Errorf("PAYHOOK_SECRETS: bad pair %q, want name=secret", pair)
		}
		out[name] = []byte(secret)
	}
	return out, nil
}

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func intEnv(key string, def int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return def, fmt.Errorf("%s: want a positive integer, got %q", key, v)
	}
	return n, nil
}

func durationEnv(key string, def time.Duration) (time.Duration, error) {
	v := os.Getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		return def, fmt.Errorf("%s: want a positive duration like 500ms or 2s, got %q", key, v)
	}
	return d, nil
}
