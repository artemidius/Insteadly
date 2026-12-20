package config

import "testing"

func TestLaunchAuthorizationConfigIsProductionOnly(t *testing.T) {
	base := withoutEnv(withoutEnv(livePackEnv(), "INSTEADLY_WITHDRAWALS_ENABLED"), "INSTEADLY_WITHDRAWALS_APPROVAL_FILE")
	if _, err := load("", base); err == nil {
		t.Fatal("live checkout without a withdrawal gate or launch authorization was accepted")
	}
	withAuthorization := append(append([]string(nil), base...), "INSTEADLY_LAUNCH_AUTHORIZATION_FILE=/synthetic/launch-authorization.json")
	cfg, err := load("", withAuthorization)
	if err != nil {
		t.Fatalf("live checkout with a launch authorization input rejected at config level: %v", err)
	}
	if cfg.Launch.AuthorizationFile != "/synthetic/launch-authorization.json" {
		t.Fatalf("launch authorization path = %q", cfg.Launch.AuthorizationFile)
	}
	if cfg.Summary()["launch.authorization_file_configured"] != true {
		t.Error("summary does not show the configured launch authorization")
	}
	if _, err := load("", setTestEnv(withAuthorization, "INSTEADLY_ENVIRONMENT", "development")); err == nil {
		t.Fatal("non-production launch authorization accepted")
	}
	if _, err := load("", setTestEnv(withAuthorization, "INSTEADLY_ENVIRONMENT", "test")); err == nil {
		t.Fatal("test-environment launch authorization accepted")
	}
}
