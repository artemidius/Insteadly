package config

import (
	"strings"
	"testing"
	"time"
)

const allRateLimitClassesJSON = `{
	"auth":{"requests":1,"window_seconds":60},
	"account":{"requests":1,"window_seconds":60},
	"intake":{"requests":1,"window_seconds":60},
	"checkout":{"requests":1,"window_seconds":60},
	"export":{"requests":1,"window_seconds":60},
	"support":{"requests":1,"window_seconds":60},
	"support_intake":{"requests":1,"window_seconds":60},
	"transcript":{"requests":1,"window_seconds":60},
	"general":{"requests":1,"window_seconds":60}
}`

func TestStage7EMonitoringDefaultsAndValidation(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if cfg.Backup.MarkerFile != "" || cfg.Backup.MaxAge != 0 {
		t.Fatalf("backup defaults = %+v", cfg.Backup)
	}
	if cfg.RateLimits.TrustedProxies != "" {
		t.Fatalf("trusted proxies default = %q", cfg.RateLimits.TrustedProxies)
	}

	if _, err := load("", []string{
		"INSTEADLY_METRICS_ENABLED=true",
		"INSTEADLY_BACKUP_MARKER_FILE=/synthetic/backup.marker",
	}); err == nil || !strings.Contains(err.Error(), "backup.max_age") {
		t.Fatalf("marker without max age error = %v", err)
	}
	if _, err := load("", []string{
		"INSTEADLY_METRICS_ENABLED=true",
		"INSTEADLY_BACKUP_MAX_AGE=24h",
	}); err == nil || !strings.Contains(err.Error(), "backup.max_age requires backup.marker_file") {
		t.Fatalf("max age without marker error = %v", err)
	}
	if _, err := load("", []string{
		"INSTEADLY_BACKUP_MARKER_FILE=/synthetic/backup.marker",
		"INSTEADLY_BACKUP_MAX_AGE=24h",
	}); err == nil || !strings.Contains(err.Error(), "backup.marker_file requires metrics.enabled") {
		t.Fatalf("marker without metrics error = %v", err)
	}
	if _, err := load("", []string{
		"INSTEADLY_METRICS_ENABLED=true",
		"INSTEADLY_BACKUP_MARKER_FILE=/synthetic/backup.marker",
		"INSTEADLY_BACKUP_MAX_AGE=-1m",
	}); err == nil || !strings.Contains(err.Error(), "backup.max_age") {
		t.Fatalf("negative max age error = %v", err)
	}
	for _, value := range []string{"not-an-ip", "127.0.0.1,", "proxy.invalid", "127.0.0.1/33"} {
		if _, err := load("", []string{"INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES=" + value}); err == nil {
			t.Fatalf("trusted proxies %q was accepted", value)
		}
	}
	cfg, err = load("", []string{
		"INSTEADLY_METRICS_ENABLED=true",
		"INSTEADLY_METRICS_ADDR=127.0.0.1:19090",
		"INSTEADLY_BACKUP_MARKER_FILE=/synthetic/backup.marker",
		"INSTEADLY_BACKUP_MAX_AGE=24h",
		"INSTEADLY_RATE_LIMITS_ENABLED=true",
		"INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES=127.0.0.1/32,::1/128",
		"INSTEADLY_RATE_LIMITS_JSON=" + allRateLimitClassesJSON,
	})
	if err != nil {
		t.Fatalf("valid monitoring env: %v", err)
	}
	if cfg.Backup.MarkerFile != "/synthetic/backup.marker" || cfg.Backup.MaxAge != 24*time.Hour {
		t.Fatalf("backup config = %+v", cfg.Backup)
	}
	if cfg.RateLimits.TrustedProxies != "127.0.0.1/32,::1/128" {
		t.Fatalf("trusted proxies = %q", cfg.RateLimits.TrustedProxies)
	}
}

func TestStage7EProductionRateLimitsRequireOwnerValues(t *testing.T) {
	cfg, err := load("", nil)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	cfg.Environment = "production"
	cfg.RateLimits = RateLimits{Enabled: true, JSON: allRateLimitClassesJSON}
	if err := cfg.ValidateMonitoring(); err == nil || !strings.Contains(err.Error(), "trusted_proxies") {
		t.Fatalf("production rate limits without trusted proxies error = %v", err)
	}
	cfg.RateLimits.TrustedProxies = "127.0.0.1/32"
	cfg.RateLimits.JSON = `{"auth":{"requests":1,"window_seconds":60}}`
	if err := cfg.ValidateMonitoring(); err == nil || !strings.Contains(err.Error(), "explicit limit for class") {
		t.Fatalf("production partial rate limits error = %v", err)
	}
	cfg.RateLimits.JSON = allRateLimitClassesJSON
	if err := cfg.ValidateMonitoring(); err != nil {
		t.Fatalf("production explicit rate limits rejected: %v", err)
	}
	cfg.RateLimits.Enabled = false
	cfg.RateLimits.TrustedProxies = ""
	if err := cfg.ValidateMonitoring(); err != nil {
		t.Fatalf("disabled production rate limits rejected: %v", err)
	}

	prodEnv := append(productionFirebaseEnv(), "INSTEADLY_RATE_LIMITS_ENABLED=true")
	if _, err := load("", prodEnv); err == nil || !strings.Contains(err.Error(), "trusted_proxies") {
		t.Fatalf("production load without trusted proxies error = %v", err)
	}
	prodEnv = append(prodEnv,
		"INSTEADLY_RATE_LIMITS_TRUSTED_PROXIES=127.0.0.1/32",
		"INSTEADLY_RATE_LIMITS_JSON="+allRateLimitClassesJSON)
	if _, err := load("", prodEnv); err != nil {
		t.Fatalf("production load with explicit owner values: %v", err)
	}
}
