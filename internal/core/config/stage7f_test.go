package config

import "testing"

func TestLaunchAuthorizationConfigIsProductionOnly(t *testing.T) {
	base := withoutEnv(withoutEnv(livePackEnv(), "INSTEADLY_WITHDRAWALS_ENABLED"), "INSTEADLY_WITHDRAWALS_APPROVAL_FILE")
	if _, err := load("", base); err == nil {
		t.Fatal("live checkout without a withdrawal gate or launch authorization was accepted")
	}
	withAuthorization := append(append([]string(nil), base...),
		"INSTEADLY_LAUNCH_AUTHORIZATION_FILE=/synthetic/launch-authorization.json",
		"INSTEADLY_CALL_PACKS_PRE_CALL_NOTICE=Synthetic owner-approved pre-call notice")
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
	withSeparateApproval := append(append([]string(nil), withAuthorization...), "INSTEADLY_WITHDRAWALS_APPROVAL_FILE=/synthetic/withdrawals-approval.json")
	if _, err := load("", withSeparateApproval); err == nil {
		t.Fatal("separate withdrawal approval file accepted without withdrawals.enabled in the temporary launch")
	}
	if _, err := load("", setTestEnv(withAuthorization, "INSTEADLY_ENVIRONMENT", "test")); err == nil {
		t.Fatal("test-environment launch authorization accepted")
	}
	if _, err := load("", withoutEnv(withAuthorization, "INSTEADLY_CALL_PACKS_PRE_CALL_NOTICE")); err == nil {
		t.Fatal("temporary launch checkout without an owner-approved pre-call notice was accepted")
	}
}

func TestProductionAuthMethodsAdmitOnlyPasswordAndGoogle(t *testing.T) {
	for _, method := range []string{"password", "google", "password,google"} {
		env := replaceEnv(productionFirebaseEnv(), "INSTEADLY_AUTH_METHODS="+method)
		if _, err := load("", env); err != nil {
			t.Errorf("production method %q rejected: %v", method, err)
		}
	}
	for _, method := range []string{"phone", "apple", "password,phone", "google,apple"} {
		env := replaceEnv(productionFirebaseEnv(), "INSTEADLY_AUTH_METHODS="+method)
		if _, err := load("", env); err == nil {
			t.Errorf("production method %q accepted", method)
		}
	}
}
