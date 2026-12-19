package outreachsmtp

import (
	"bytes"
	"encoding/base64"
	"strings"
	"testing"
)

const (
	testAccount  = "alex.chen@" + Domain
	testPassword = "abcdfghijklmnopq"
)

func sample(t *testing.T) Message {
	t.Helper()
	t.Setenv(KeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0x19}, 32)))
	t.Setenv(EnabledEnv, "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U1_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "true")
	t.Setenv("BILLIONMAIL_OKWHIP_U2_PUBLIC_ORIGIN", u2Origin)
	t.Setenv("OKWHIP_AB_TEST_RECIPIENTS", "")
	credential, err := Seal(testAccount, testPassword)
	if err != nil {
		t.Fatal(err)
	}
	return Message{
		Email: testAccount, Name: "Alex Chen", Credential: credential,
		To: "buyer@kitchen.example", Subject: "Question about café supplies",
		Body:    "Hello!\r\nWould you like a culinary supply catalogue?\n.\nThank you.",
		Company: "Example Culinary LLC", PostalAddress: "101 Sample Road\nExample City, NY 10000",
		UnsubscribeURL: u2Prefix + base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{0xa4}, 32)),
	}
}

func TestCredentialBinding(t *testing.T) {
	m := sample(t)
	second, err := Seal(m.Email, "abcd fghi jklm nopq")
	if err != nil || second == m.Credential || strings.Contains(second, testPassword) {
		t.Fatal("credential must be randomly sealed")
	}
	plain, err := openCredential(m.Email, second)
	if err != nil || string(plain) != testPassword {
		t.Fatal("grouped password roundtrip")
	}
	clear(plain)
	if CheckCredential("other@"+Domain, m.Credential) != ErrCredential {
		t.Fatal("credential accepted for a different sender")
	}
	for _, credential := range []string{"", testPassword, "v0." + second[3:], second[:10], second + "=", second[:9] + "!!" + second[11:]} {
		if CheckCredential(m.Email, credential) != ErrCredential {
			t.Fatal("malformed credential accepted")
		}
	}
	tampered, _ := base64.RawURLEncoding.DecodeString(second[len(credentialVersion):])
	tampered[len(tampered)-1] ^= 1
	if CheckCredential(m.Email, credentialVersion+base64.RawURLEncoding.EncodeToString(tampered)) != ErrCredential {
		t.Fatal("tampered credential accepted")
	}
	for _, bad := range []string{"", "short", "1234 5678 9012 3456 ", "abcdefghijklmn\r\n", strings.Repeat("x", 17)} {
		if _, err = Seal(m.Email, bad); err != ErrCredential {
			t.Fatal("malformed app password accepted")
		}
	}
	if !KeyReady() {
		t.Fatal("valid key rejected")
	}
	t.Setenv(KeyEnv, base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{0xa2}, 32)))
	if CheckCredential(m.Email, second) != ErrCredential {
		t.Fatal("old ciphertext accepted with different key")
	}
	for _, bad := range []string{"", "invalid", base64.StdEncoding.EncodeToString(make([]byte, 32)), base64.StdEncoding.EncodeToString(make([]byte, 16))} {
		t.Setenv(KeyEnv, bad)
		if KeyReady() {
			t.Fatal("invalid key accepted")
		}
		if _, err := Seal(m.Email, testPassword); err != ErrCredential {
			t.Fatal("key fallback")
		}
	}
}

func TestProviderBoundClientPasswords(t *testing.T) {
	m := sample(t)
	if ProviderOf(m.Credential) != ProviderGmail || !strings.HasPrefix(m.Credential, "v1.") {
		t.Fatal("Workspace envelope changed")
	}
	ali, err := SealFor(ProviderAliyun, m.Email, testPassword)
	if err != nil || ProviderOf(ali) != ProviderAliyun || CheckCredential(m.Email, ali) != nil {
		t.Fatal("AliMail credential round trip failed")
	}
	if CheckCredential("other@"+Domain, ali) != ErrCredential ||
		CheckCredential(m.Email, strings.Replace(ali, aliCredentialVersion, credentialVersion, 1)) != ErrCredential ||
		CheckCredential(m.Email, strings.Replace(m.Credential, credentialVersion, aliCredentialVersion, 1)) != ErrCredential {
		t.Fatal("changed provider or sender accepted")
	}
	grouped := "abcd fghi jklm no!q"
	special, err := SealFor(ProviderAliyun, m.Email, grouped)
	if err != nil {
		t.Fatal(err)
	}
	plain, err := openCredential(m.Email, special)
	defer clear(plain)
	if err != nil || string(plain) != strings.ReplaceAll(grouped, " ", "") {
		t.Fatal("grouped AliMail password changed")
	}
	if _, err := SealFor(ProviderGmail, m.Email, grouped); err != ErrCredential {
		t.Fatal("Workspace syntax changed")
	}
	for _, bad := range []string{"", "Aliyun", "smtp.example.org"} {
		if _, err := SealFor(bad, m.Email, testPassword); err != ErrCredential {
			t.Fatal("invalid provider accepted")
		}
	}
	for _, bad := range []string{"", "short", testPassword + "a", testPassword[:15] + "\n", "abcd fghijklmnopq", testPassword[:15] + "\x00"} {
		if _, err := SealFor(ProviderAliyun, m.Email, bad); err != ErrCredential {
			t.Fatal("invalid AliMail password accepted")
		}
	}
	for _, bad := range []string{"", "v1.", "aliyun.v1.", ali + "=", "invalid." + ali, ali[:len(ali)-1] + "!"} {
		if ProviderOf(bad) != "" {
			t.Fatal("unknown or malformed ciphertext labeled as a usable provider")
		}
	}
}

func TestEnvelopeAndHeaderRejection(t *testing.T) {
	m := sample(t)
	for _, sender := range []string{"a@okwhipwholesale.com", "a@sub." + Domain, "sales@" + Domain, "Alex <" + testAccount + ">", testAccount + "\nBcc: b@example.org", "user+alias@" + Domain} {
		if _, err := Seal(sender, testPassword); err != ErrIdentity {
			t.Fatal("sender accepted outside personal account policy")
		}
	}
	for _, mutate := range []func(*Message){
		func(m *Message) { m.Email = "a@okwhipwholesale.com" },
		func(m *Message) { m.Name = "Alex\r\nX-Bcc: somebody" },
		func(m *Message) { m.Name = " " },
		func(m *Message) { m.Subject = "hello\nBcc: test@example.org" },
		func(m *Message) { m.To = "Name <buyer@kitchen.example>" },
		func(m *Message) { m.To += ",extra@example.org" },
		func(m *Message) { m.To += "\r\nX: x" },
		func(m *Message) { m.Company = " " },
		func(m *Message) { m.PostalAddress = "" },
		func(m *Message) { m.Body = "\x00" },
		func(m *Message) { m.UnsubscribeURL += "&email=extra@example.org" },
		func(m *Message) { m.UnsubscribeURL += "\nBcc: test@example.org" },
		func(m *Message) { m.UnsubscribeURL = strings.Replace(m.UnsubscribeURL, "https:", "http:", 1) },
		func(m *Message) {
			m.UnsubscribeURL = strings.Replace(m.UnsubscribeURL, u2Origin, u2Origin+"@evil.invalid", 1)
		},
		func(m *Message) { m.UnsubscribeURL = strings.Replace(m.UnsubscribeURL, "unsubscribe", "open", 1) },
		func(m *Message) { m.UnsubscribeURL = u2Prefix + "short" },
	} {
		attempt := m
		mutate(&attempt)
		if _, err := render(attempt); err == nil {
			t.Fatal("invalid sender, recipient, message or link accepted")
		}
	}
}
