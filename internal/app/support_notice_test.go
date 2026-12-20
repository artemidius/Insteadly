package app

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestProductionRefusesProvisionalSupportNotice(t *testing.T) {
	cfg := testConfig(t)
	cfg.Environment = "production"
	cfg.Support.NoticeFile = filepath.Join("..", "..", "deploy", "phase7e", "support-notice.provisional.json")
	_, err := New(cfg)
	if err == nil || !strings.Contains(err.Error(), "support notice") ||
		!strings.Contains(err.Error(), "approved support notice is required in production") {
		t.Fatalf("production provisional support notice err = %v", err)
	}
}
