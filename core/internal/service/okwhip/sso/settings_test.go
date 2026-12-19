package sso

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/golang-jwt/jwt/v5"
)

// Synthetic values only; nothing here touches a real Google or Access tenant.
const savedSecret = "synthetic-client-secret"

var providerEnv = []string{"BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID", "BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE", "BILLIONMAIL_OKWHIP_ACCESS_TEAM_DOMAIN", "BILLIONMAIL_OKWHIP_ACCESS_AUD"}

// isolateSettings points the saved settings file and the local secret key at a
// private temporary directory for this test.
func isolateSettings(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "supplier")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := settingsPath
	path := filepath.Join(dir, ".okwhip-sso.json")
	settingsPath = func() string { return path }
	t.Cleanup(func() { settingsPath = old })
	t.Setenv("BILLIONMAIL_AI_MASTER_KEY_FILE", filepath.Join(dir, ".ai-master-key"))
	return path
}

func productionWithoutDeploymentValues(t *testing.T) string {
	t.Helper()
	path := isolateSettings(t)
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	t.Setenv("BILLIONMAIL_OKWHIP_PUBLIC_URL", publicURL)
	for _, name := range providerEnv {
		t.Setenv(name, "")
	}
	return path
}

func fullInput() SettingsInput {
	return SettingsInput{GoogleEnabled: true, GoogleClientID: clientID, GoogleSecret: savedSecret,
		AccessEnabled: true, AccessTeamDomain: team, AccessAUD: accessAUD}
}

func TestProductionProfileStartsUnconfiguredButNotHardOff(t *testing.T) {
	path := productionWithoutDeploymentValues(t)
	view, err := GetSettings()
	if err != nil || view.Google.Source != "none" || view.Access.Source != "none" || view.Google.Available || view.Access.Available {
		t.Fatalf("fresh production profile must report unconfigured: %+v %v", view, err)
	}
	if m := Available(); !m.Password || m.Google || m.Access {
		t.Fatalf("unconfigured providers reported available: %+v", m)
	}
	if view.Google.RedirectURL != publicURL+"/api/okwhip/auth/google/callback" || view.Access.LoginPath != publicURL+"/api/okwhip/auth/cf/login" {
		t.Fatalf("callback values for the owner to register are wrong: %+v", view)
	}
	view, err = SaveSettings(fullInput())
	if err != nil || !view.Google.Available || !view.Access.Available || view.Google.Source != "saved" || !view.Google.HasSecret {
		t.Fatalf("complete saved configuration must enable both providers under production-v1: %+v %v", view, err)
	}
	if m := Available(); !m.Google || !m.Access {
		t.Fatalf("login page does not offer the saved providers: %+v", m)
	}
	raw, _ := os.ReadFile(path)
	viewJSON, _ := json.Marshal(view)
	if strings.Contains(string(raw), savedSecret) || strings.Contains(string(viewJSON), savedSecret) || strings.Contains(string(viewJSON), "enc:v1:") {
		t.Fatal("client secret stored or returned in plaintext/ciphertext form")
	}
	if !strings.Contains(string(raw), "enc:v1:") {
		t.Fatal("client secret not encrypted at rest")
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o600 {
		t.Fatalf("settings file mode %v", info.Mode().Perm())
	}
	config, err := LoadGoogle()
	if err != nil || config.ClientSecret != savedSecret || config.ClientID != clientID {
		t.Fatal("saved secret does not decrypt for the token exchange")
	}
}

func TestSettingsSecretLifecycleAndMisconfiguration(t *testing.T) {
	productionWithoutDeploymentValues(t)
	if _, err := SaveSettings(SettingsInput{GoogleEnabled: true, GoogleClientID: clientID}); err == nil {
		t.Fatal("Google enabled without a secret")
	}
	if _, err := SaveSettings(SettingsInput{AccessEnabled: true, AccessTeamDomain: team}); err == nil {
		t.Fatal("Access enabled without AUD")
	}
	if view, _ := GetSettings(); view.Google.Source != "none" {
		t.Fatal("rejected save was partially written")
	}
	if _, err := SaveSettings(fullInput()); err != nil {
		t.Fatal(err)
	}
	keep := fullInput()
	keep.GoogleSecret = ""
	if view, err := SaveSettings(keep); err != nil || !view.Google.HasSecret || !view.Google.Available {
		t.Fatalf("empty secret field must keep the stored secret: %+v %v", view, err)
	}
	other := keep
	other.GoogleClientID = "999999999999-anotherclientid000000000000.apps.googleusercontent.com"
	if _, err := SaveSettings(other); err == nil {
		t.Fatal("new client ID kept the old client's secret and stayed enabled")
	}
	other.GoogleEnabled = false
	if view, err := SaveSettings(other); err != nil || view.Google.HasSecret || view.Google.Available {
		t.Fatalf("changing client ID must drop the old secret: %+v %v", view, err)
	}
	if _, err := SaveSettings(fullInput()); err != nil {
		t.Fatal(err)
	}
	clear := fullInput()
	clear.GoogleSecret, clear.ClearGoogleSecret, clear.GoogleEnabled = "", true, false
	if view, err := SaveSettings(clear); err != nil || view.Google.HasSecret || view.Google.Available {
		t.Fatalf("clear secret did not disable Google: %+v %v", view, err)
	}
	bad := map[string]SettingsInput{
		"client id":   {GoogleClientID: "evil.example.org"},
		"secret":      {GoogleClientID: clientID, GoogleSecret: "has space inside"},
		"short":       {GoogleClientID: clientID, GoogleSecret: "short"},
		"team":        {AccessTeamDomain: "team.cloudflareaccess.com.evil.org"},
		"aud":         {AccessAUD: "not-hex"},
		"allow entry": {AllowedEmails: []string{"not an email"}},
		"allow size":  {AllowedEmails: make([]string, 51)},
	}
	for i := range bad["allow size"].AllowedEmails {
		bad["allow size"].AllowedEmails[i] = "a@example.org"
	}
	for name, input := range bad {
		if _, err := SaveSettings(input); err == nil {
			t.Fatalf("%s accepted", name)
		}
	}
	if view, err := SaveSettings(SettingsInput{AllowedEmails: []string{" Owner@Example.org ", "@Example.org", "owner@example.org", ""}}); err != nil ||
		strings.Join(view.AllowedEmails, ",") != "owner@example.org,@example.org" {
		t.Fatalf("allow list not normalized: %+v %v", view, err)
	}
}

func TestDeploymentValuesWinOverSavedSettings(t *testing.T) {
	productionWithoutDeploymentValues(t)
	if _, err := SaveSettings(fullInput()); err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(t.TempDir(), "deploy-secret")
	if err := os.WriteFile(secret, []byte("deployment-secret-value\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_ID", "111111111111-deploymentclient00000000000.apps.googleusercontent.com")
	t.Setenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE", secret)
	view, _ := GetSettings()
	config, err := LoadGoogle()
	if err != nil || view.Google.Source != "deployment" || config.ClientSecret != "deployment-secret-value" || strings.Contains(mustJSON(view), "deployment-secret-value") {
		t.Fatalf("deployment value must win and stay masked: %+v %v", view, err)
	}
	// A half-set deployment value disables rather than silently falling back.
	t.Setenv("BILLIONMAIL_OKWHIP_GOOGLE_CLIENT_SECRET_FILE", "")
	if _, err := LoadGoogle(); err == nil {
		t.Fatal("incomplete deployment values fell back to saved settings")
	}
}

func TestUnreadableSettingsFailClosed(t *testing.T) {
	path := productionWithoutDeploymentValues(t)
	if _, err := SaveSettings(fullInput()); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := GetSettings(); !errors.Is(err, ErrSettingsStorage) {
		t.Fatal("loose settings file accepted")
	}
	if m := Available(); m.Google || m.Access {
		t.Fatal("provider offered from untrusted settings file")
	}
	if _, err := checkIdentity(ProviderGoogle, "owner@example.org", true); !errors.Is(err, ErrInvalid) {
		t.Fatal("allow list check did not fail closed")
	}
	if _, err := SaveSettings(fullInput()); err == nil {
		t.Fatal("save overwrote an untrusted file")
	}
	_ = os.Chmod(path, 0o600)
	_ = os.Chmod(filepath.Dir(path), 0o755)
	if _, err := SaveSettings(fullInput()); !errors.Is(err, ErrSettingsStorage) {
		t.Fatal("save into a group/world-accessible directory")
	}
}

func TestSavedGoogleSettingsCompleteCallbackFlow(t *testing.T) {
	f := newFixture(t)
	for _, name := range providerEnv {
		t.Setenv(name, "")
	}
	if _, _, err := f.flow(IntentLogin, 0, nil); !errors.Is(err, ErrDisabled) {
		t.Fatalf("callback flow ran with nothing configured: %v", err)
	}
	if _, err := SaveSettings(fullInput()); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.flow(IntentBind, 1, nil); err != nil {
		t.Fatalf("bind with saved settings: %v", err)
	}
	result, start, err := f.flow(IntentLogin, 0, nil)
	if err != nil || result.AccountID != 1 {
		t.Fatalf("login with saved settings: %+v %v", result, err)
	}
	if account, _, err := RedeemTicket(context.Background(), result.Ticket, start.BrowserBinding); err != nil || account != 1 {
		t.Fatalf("redeem: %d %v", account, err)
	}
	if err := f.accessBind(1, f.accessToken(nil)); err != nil {
		t.Fatalf("Access bind with saved settings: %v", err)
	}
	if account, err := AccessLogin(context.Background(), f.db, f.accessToken(nil)); err != nil || account != 1 {
		t.Fatalf("Access login with saved settings: %d %v", account, err)
	}
}

func TestAllowListNarrowsBothProviders(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if _, _, err := f.flow(IntentBind, 1, nil); err != nil {
		t.Fatal(err)
	}
	if err := f.accessBind(1, f.accessToken(nil)); err != nil {
		t.Fatal(err)
	}
	if _, err := SaveSettings(SettingsInput{AllowedEmails: []string{"@other.example"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.flow(IntentLogin, 0, nil); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("Google login outside the allow list: %v", err)
	}
	if _, err := AccessLogin(ctx, f.db, f.accessToken(nil)); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("Access login outside the allow list: %v", err)
	}
	if _, err := SaveSettings(SettingsInput{AllowedEmails: []string{"@example.org"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.flow(IntentLogin, 0, func(c jwt.MapClaims) { c["email_verified"] = false }); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("unverified Google email passed the allow list: %v", err)
	}
	if _, _, err := f.flow(IntentLogin, 0, func(c jwt.MapClaims) { c["email"] = "owner@example.org.evil" }); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("suffix lookalike passed the allow list: %v", err)
	}
	if result, _, err := f.flow(IntentLogin, 0, nil); err != nil || result.AccountID != 1 {
		t.Fatalf("listed domain rejected: %v", err)
	}
	if account, err := AccessLogin(ctx, f.db, f.accessToken(nil)); err != nil || account != 1 {
		t.Fatalf("listed domain rejected by Access: %v", err)
	}
	if _, err := SaveSettings(SettingsInput{AllowedEmails: []string{"second@example.org"}}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.flow(IntentLogin, 0, nil); !errors.Is(err, ErrNotAllowed) {
		t.Fatalf("exact entry matched another address: %v", err)
	}
}

func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}
