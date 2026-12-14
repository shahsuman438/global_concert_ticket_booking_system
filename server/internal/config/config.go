// Package config loads server configuration from environment variables.
package config

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

type Config struct {
	Port               string
	DatabaseURL        string
	RunMigrations      bool
	DBMaxConns         int32
	CORSAllowedOrigins []string
	// WorkerEnabled runs queued tasks in this process.
	WorkerEnabled bool
	// EmailFailureRate is the share of simulated email sends that fail.
	EmailFailureRate float64
	// AdminLoginKey is the key the admin signs in with. Never log it.
	AdminLoginKey string
}

func Load() (Config, error) {
	if err := loadDotEnv(); err != nil {
		return Config{}, err
	}

	cfg := Config{
		Port:          getenv("PORT", "8080"),
		DatabaseURL:   os.Getenv("DATABASE_URL"),
		RunMigrations: getenv("RUN_MIGRATIONS", "true") == "true",
		AdminLoginKey: strings.TrimSpace(os.Getenv("ADMIN_LOGIN_KEY")),
	}
	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	maxConns, err := strconv.ParseInt(getenv("DB_MAX_CONNS", "20"), 10, 32)
	if err != nil || maxConns < 1 {
		return Config{}, errors.New("DB_MAX_CONNS must be a positive number")
	}
	cfg.DBMaxConns = int32(maxConns)
	cfg.WorkerEnabled, err = strconv.ParseBool(getenv("WORKER_ENABLED", "true"))
	if err != nil {
		return Config{}, errors.New("WORKER_ENABLED must be true or false")
	}
	cfg.EmailFailureRate, err = strconv.ParseFloat(getenv("EMAIL_FAILURE_RATE", "0"), 64)
	// Written so that NaN is rejected too.
	if err != nil || !(cfg.EmailFailureRate >= 0 && cfg.EmailFailureRate <= 1) {
		return Config{}, errors.New("EMAIL_FAILURE_RATE must be a number from 0 to 1")
	}
	for _, origin := range strings.Split(os.Getenv("CORS_ALLOWED_ORIGINS"), ",") {
		if origin = strings.TrimSpace(origin); origin != "" {
			cfg.CORSAllowedOrigins = append(cfg.CORSAllowedOrigins, origin)
		}
	}
	return cfg, nil
}

// loadDotEnv loads server/.env for local development. It walks up from the
// working directory to the module root (the directory with go.mod), so it works
// whether the server is started from server/, server/cmd/ or server/cmd/api/.
// Variables already set in the environment take precedence, and a missing file
// is not an error (in Docker, configuration comes from the environment).
func loadDotEnv() error {
	dir, err := os.Getwd()
	if err != nil {
		return nil
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			path := filepath.Join(dir, ".env")
			if _, err := os.Stat(path); err != nil {
				return nil
			}
			return godotenv.Load(path)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return nil
		}
		dir = parent
	}
}

func getenv(key, fallback string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return fallback
}
