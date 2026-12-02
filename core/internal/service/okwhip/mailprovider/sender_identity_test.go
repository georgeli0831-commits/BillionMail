package mailprovider

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/mail"
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSenderIdentityIsBoundToCurrentProviderSettings(t *testing.T) {
	isolate(t)
	input := SettingsInput{
		Enabled: true, APIKey: key, Domains: []string{"example.com", "example.org"},
		SenderIdentities: []SenderIdentity{{Email: "sales@EXAMPLE.com", DisplayName: " OK Wholesale ", ReplyTo: "reply@example.com", ReplyConfirmed: true}},
	}
	view, err := SaveSettings(input)
	want := SenderIdentity{Email: "sales@example.com", DisplayName: "OK Wholesale", ReplyTo: "reply@example.com", ReplyConfirmed: true}
	if err != nil || !view.Ready || !reflect.DeepEqual(view.SenderIdentities, []SenderIdentity{want}) {
		t.Fatalf("saved sender identity: %+v, %v", view, err)
	}
	resolved, err := ResolveSender("Sales@EXAMPLE.COM")
	if err != nil || resolved != want {
		t.Fatalf("resolved sender identity: %+v, %v", resolved, err)
	}
	cfg, err := loadConfig()
	if err != nil {
		t.Fatal(err)
	}
	req, err := build(cfg, Mail{
		From: resolved.From(), ReplyTo: resolved.ReplyTo,
		To: []string{"buyer@example.invalid"}, Subject: "Synthetic preview", Text: "Synthetic only",
	})
	from, parseErr := mail.ParseAddress(req.From)
	if err != nil || parseErr != nil || from.Address != want.Email || from.Name != want.DisplayName || req.ReplyTo != want.ReplyTo {
		t.Fatalf("wire envelope: %+v, %v, %v", req, err, parseErr)
	}
	if _, err := ResolveSender("spare@example.com"); !errors.Is(err, ErrSenderIdentity) {
		t.Fatalf("unlisted address on an allowed domain: %v", err)
	}
	raw, err := json.Marshal(view)
	if err != nil || strings.Contains(string(raw), key) {
		t.Fatal("settings view leaked the provider key")
	}
	input.SenderIdentities = nil
	input.APIKey = ""
	input.Domains = []string{"example.com"}
	if view, err := SaveSettings(input); err != nil || len(view.SenderIdentities) != 1 {
		t.Fatalf("legacy settings save lost an existing identity: %+v, %v", view, err)
	}
	input.Enabled = false
	if _, err := SaveSettings(input); err != nil {
		t.Fatal(err)
	}
	if _, err := ResolveSender(want.Email); !errors.Is(err, ErrDisabled) {
		t.Fatalf("disabled provider resolved a sending identity: %v", err)
	}
	input.Enabled = true
	input.Domains = []string{"example.org"}
	if view, err := SaveSettings(input); err != nil || len(view.SenderIdentities) != 0 {
		t.Fatalf("removed sender domain still retained an identity: %+v, %v", view, err)
	}
	if _, err := ResolveSender(want.Email); !errors.Is(err, ErrSenderIdentity) {
		t.Fatalf("removed sender domain still resolved an identity: %v", err)
	}
}

func TestInvalidSenderIdentityDoesNotChangeSettings(t *testing.T) {
	path := isolate(t)
	valid := SenderIdentity{Email: "sales@example.com", DisplayName: "OK Wholesale", ReplyTo: "sales@example.com", ReplyConfirmed: true}
	in := SettingsInput{Domains: []string{"example.com", "example.org"}, SenderIdentities: []SenderIdentity{valid}}
	if _, err := SaveSettings(in); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name string
		edit func(*SenderIdentity)
	}{
		{"unapproved sender domain", func(value *SenderIdentity) { value.Email = "sales@unknown.invalid" }},
		{"reply domain mismatch", func(value *SenderIdentity) { value.ReplyTo = "reply@example.org" }},
		{"reply not verified", func(value *SenderIdentity) { value.ReplyConfirmed = false }},
		{"sender header injection", func(value *SenderIdentity) { value.Email = "sales@example.com\r\nBcc: trap@example.com" }},
		{"reply header injection", func(value *SenderIdentity) { value.ReplyTo = "sales@example.com\nBcc: trap@example.com" }},
		{"display name header injection", func(value *SenderIdentity) { value.DisplayName = "X\nBcc: trap@example.com" }},
		{"embedded display in address", func(value *SenderIdentity) { value.Email = "Name <sales@example.com>" }},
		{"reserved from address alias", func(value *SenderIdentity) { value.Email = "contact+alias@example.com" }},
		{"empty display name", func(value *SenderIdentity) { value.DisplayName = " " }},
	} {
		t.Run(test.name, func(t *testing.T) {
			item := valid
			test.edit(&item)
			in.SenderIdentities = []SenderIdentity{item}
			if _, err := SaveSettings(in); err == nil {
				t.Fatal("invalid identity accepted")
			}
			raw, err := os.ReadFile(path)
			if err != nil || string(raw) != string(before) {
				t.Fatal("invalid identity altered private settings")
			}
		})
	}
	duplicate := valid
	duplicate.Email = strings.ToUpper(valid.Email)
	in.SenderIdentities = []SenderIdentity{valid, duplicate}
	if _, err := SaveSettings(in); !errors.Is(err, errSenderDuplicate) {
		t.Fatalf("case-variant duplicate accepted: %v", err)
	}
	in.SenderIdentities = nil
	for i := range MaxSenderIdentities + 1 {
		item := valid
		item.Email = fmt.Sprintf("sales%d@example.com", i)
		in.SenderIdentities = append(in.SenderIdentities, item)
	}
	if _, err := SaveSettings(in); !errors.Is(err, errSenderLimit) {
		t.Fatalf("excessive identity list accepted: %v", err)
	}
	in.SenderIdentities = []SenderIdentity{}
	if view, err := SaveSettings(in); err != nil || len(view.SenderIdentities) != 0 {
		t.Fatalf("explicit empty list did not clear identities: %+v, %v", view, err)
	}
}
