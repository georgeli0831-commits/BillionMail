package whatsapp

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestMetadataNeverClaimsProviderConnected(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "")
	if status := Metadata(); status.Enabled || status.CanSend || status.ConnectionStatus != "not_configured" || status.OfficialWindowStatus != "unknown" {
		t.Fatal(status)
	}
	flags(t)
	t.Setenv("WHATSAPP_ACCESS_TOKEN", "synthetic-do-not-use")
	if status := Metadata(); !status.Enabled || status.CanSend || status.Provider != "cloud_api" || status.Mode != "manual_workspace" || status.ConnectionStatus != "not_configured" || status.OfficialWindowStatus != "unknown" {
		t.Fatal(status)
	}
}

func TestWorkspaceDefaultOffAndDependencyFlags(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_W1_ENABLED", "")
	if _, err := NewStore(nil).Get(context.Background(), 1); !errors.Is(err, ErrDisabled) {
		t.Fatal(err)
	}
	for _, key := range []string{"U3", "U1", "BM4"} {
		t.Run(key, func(t *testing.T) {
			flags(t)
			t.Setenv("BILLIONMAIL_OKWHIP_"+key+"_ENABLED", "")
			if ValidateConfig() == nil {
				t.Fatal("missing dependency accepted")
			}
		})
	}
}

func TestIdentityReferenceBoundsAndOptionalPhone(t *testing.T) {
	valid, err := validateIdentity(input(1))
	if err != nil || valid.Phone != "" {
		t.Fatal(err)
	}
	for _, change := range []func(*IdentityInput){
		func(i *IdentityInput) { i.CompanyID = 0 }, func(i *IdentityInput) { i.AccountRef = "bad account" },
		func(i *IdentityInput) { i.UserID = "" }, func(i *IdentityInput) { i.Phone = "15551234567" },
		func(i *IdentityInput) { i.Phone = "+01234567" }, func(i *IdentityInput) { i.DisplayName = " " },
		func(i *IdentityInput) { i.Notes = strings.Repeat("x", 1001) },
	} {
		invalid := input(1)
		change(&invalid)
		if _, err := validateIdentity(invalid); !errors.Is(err, ErrInvalid) {
			t.Fatal("invalid identity accepted")
		}
	}
	valid.Phone = "+15551234567"
	if _, err := validateIdentity(valid); err != nil {
		t.Fatal(err)
	}
}

func TestDraftReferencesAreBoundedAndNeverEmailHTML(t *testing.T) {
	valid := DraftInput{Kind: "image_caption", ImageURL: "https://synthetic.example.invalid/image.png", Caption: "Synthetic reference", Language: "en-US"}
	if !validDraft(valid) {
		t.Fatal("valid reference refused")
	}
	for _, link := range []string{"http://example.com/a", "https://user:secret@example.com/a", "https://127.0.0.1/a", "https://[::1]/a", "https://localhost/a", "https://host.local/a", "https://example.com:8443/a", "https://example.com/a#fragment"} {
		bad := valid
		bad.ImageURL = link
		if validDraft(bad) {
			t.Fatalf("unsafe reference accepted: %s", link)
		}
	}
	for _, bad := range []DraftInput{{Kind: "html", Text: "<h1>email</h1>"}, {Kind: "text", Text: ""}, {Kind: "text", Text: "hello", Caption: "mix"}, {Kind: "text", Text: "hello", ID: 1, Version: 0}, {Kind: "image_caption", Text: "mix", ImageURL: valid.ImageURL}} {
		if validDraft(bad) {
			t.Fatal("invalid message shape accepted")
		}
	}
}

func TestPaginationAndSafeStorageErrors(t *testing.T) {
	for _, page := range [][2]int{{0, 0}, {51, 0}, {1, -1}, {50, 1000001}} {
		if validPage(page[0], page[1]) {
			t.Fatal("out-of-bounds page")
		}
	}
	if !errors.Is(safeError(errors.New("private SQL/customer data")), ErrUnavailable) {
		t.Fatal("storage details escaped")
	}
}
