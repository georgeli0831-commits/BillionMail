package unsubscribe

import (
	"context"
	"errors"
	"testing"
)

func enableU2(t *testing.T) {
	t.Helper()
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv(PublicOriginEnv, "https://mail.example.invalid")
}

func TestDeployedProfileRequiresRecipientProofBeforeManualProcessing(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "production-v1")
	for _, issuance := range []string{"false", "true"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", issuance)
		if _, err := New(nil).Manual(context.Background(), "", "", nil); !errors.Is(err, ErrRecipientProofRequired) {
			t.Fatalf("issuance=%s: missing recipient proof reached manual processing: %v", issuance, err)
		}
	}
	t.Setenv("BILLIONMAIL_OKWHIP_DEPLOY_PROFILE", "")
	if !AllowManualAcceptance() {
		t.Fatal("unset deployment profile lost its original local behavior")
	}
}

func TestU2ConfigurationRequiresLiteralFlagsAndTrustedOrigin(t *testing.T) {
	for _, flag := range []string{"", "false", "TRUE"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", flag)
		if Enabled() || ValidateConfig() != nil {
			t.Fatal("off flag validated unrelated settings")
		}
		if _, err := New(nil).Issue(context.Background(), Reference{}); !errors.Is(err, ErrDisabled) {
			t.Fatal(err)
		}
	}
	enableU2(t)
	for _, env := range []string{"BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_BM4_ENABLED"} {
		t.Setenv(env, "false")
		if ValidateConfig() == nil {
			t.Fatal("missing prerequisite accepted", env)
		}
		t.Setenv(env, "true")
	}
	for _, origin := range []string{"", "http://mail.example.invalid", "https://user:pass@mail.example.invalid", "https://mail.example.invalid/path", "https://mail.example.invalid/?x=1", "https://mail.example.invalid/#", "https://localhost", "https://127.0.0.1", "https://10.0.0.1", "https://[::1]", "https://mail.example.invalid:70000", "https://mail.example.invalid:"} {
		t.Setenv(PublicOriginEnv, origin)
		if ValidateConfig() == nil {
			t.Fatalf("untrusted origin accepted: %q", origin)
		}
	}
	for _, origin := range []string{"https://mail.example.invalid", "https://mail.example.invalid/", "https://mail.example.invalid:8443"} {
		t.Setenv(PublicOriginEnv, origin)
		if err := ValidateConfig(); err != nil {
			t.Fatal(err)
		}
	}
}

func TestU2ImmutableReferenceAndUnavailableErrorsAreDistinct(t *testing.T) {
	enableU2(t)
	ref := Reference{Recipient: "original@example.invalid", GroupID: 1, APITemplateID: 4, Provenance: "api"}
	for _, mutate := range []func(*Reference){
		func(r *Reference) { r.Recipient = "domain.invalid" }, func(r *Reference) { r.Recipient = "Name <original@example.invalid>" },
		func(r *Reference) { r.GroupID = 0 }, func(r *Reference) { r.APITemplateID = 0 },
		func(r *Reference) { r.TaskID = 2 }, func(r *Reference) { r.Provenance = "" },
		func(r *Reference) { r.LogID = -1 },
	} {
		invalid := ref
		mutate(&invalid)
		_, err := New(nil).Issue(context.Background(), invalid)
		var validation *ValidationError
		if !errors.As(err, &validation) || IsUnavailable(err) {
			t.Fatal("invalid immutable input was retryable", err)
		}
	}
	if _, err := New(nil).Issue(context.Background(), ref); !IsUnavailable(err) {
		t.Fatal("missing DB was permanent", err)
	}
	wrapped := &UnavailableError{errors.New("sensitive SQL cause")}
	if wrapped.Error() != "unsubscribe service temporarily unavailable" || !IsUnavailable(wrapped) {
		t.Fatal("unsafe error text")
	}
}
