package channelcontact

import (
	"errors"
	"strings"
	"testing"
)

func TestNormalizeExplicitInternationalPhone(t *testing.T) {
	for _, raw := range []string{"+12025550100", " +1 (202) 555-0100 ", "+1-202-555-0100", "+(1) 202 555 0100"} {
		phone, err := NormalizePhone(raw)
		if err != nil || phone != "+12025550100" {
			t.Fatalf("explicit formatting rejected: %q", raw)
		}
	}
	for _, raw := range []string{"", "12025550100", "0012025550100", "2025550100", "+012025550100", "+123456", "+1234567890123456", "+1 202 555 0100 ext 2", "tel:+12025550100", "+1.202.555.0100", "+12025550100/+12025550101", "+1 (202 5550100", "+1 )202( 5550100", "+1 () 2025550100", "+1 ((202))5550100", "+44 (0)20 7946 0100", "+1 202 5550100-", "+１２０２５５５０１００", "+12025550100\n", "\t+12025550100", string([]byte{'+', 0xff}), "+1" + strings.Repeat(" ", 80) + "2025550100"} {
		if value, err := NormalizePhone(raw); !errors.Is(err, ErrInvalidPhone) || value != "" {
			t.Fatalf("ambiguous phone accepted: %q", raw)
		}
	}
}

func TestOfficialWhatsAppLinkCanonicalStripsPrefilledText(t *testing.T) {
	for _, raw := range []string{"https://wa.me/12025550100", "https://wa.me/12025550100?text=Hello%20customer", "HTTPS://WA.ME/12025550100?text=", "https://wa.me/12025550100?"} {
		link, err := ParseWhatsAppURL(raw)
		if err != nil || link.Canonical != "https://wa.me/12025550100" || link.PhoneE164 != "+12025550100" {
			t.Fatal("official explicit link normalization failed", err)
		}
	}
}

func TestWhatsAppLinkRejectsAlternateTargetsAndAmbiguousNumbers(t *testing.T) {
	for _, raw := range []string{"http://wa.me/12025550100", "//wa.me/12025550100", "https://wa.me.evil.invalid/12025550100", "https://wa.me@evil.invalid/12025550100", "https://evil@wa.me/12025550100", "https://wa.me:443/12025550100", "https://wa.me./12025550100", "https://www.wa.me/12025550100", "https://api.whatsapp.com/send?phone=12025550100", "https://chat.whatsapp.com/group", "https://wa.me/+12025550100", "https://wa.me/0012025550100", "https://wa.me/12025550100/", "https://wa.me/12025550100/other", "https://wa.me/%31%32%30%32%35%35%35%30%31%30%30", "https://wa.me/?text=Hi", "https://wa.me/12025550100#view", "https://wa.me/12025550100?phone=12025550101", "https://wa.me/12025550100?text=a&text=b", "https://wa.me/12025550100?text=%XX", "https://wa.me/12025550100?text=%FF", "https://wa.me/12025550100?text=Hi&utm_source=test", "https://wa.me\\@evil.invalid/12025550100", "https://wa.me/12025550100\n"} {
		if link, err := ParseWhatsAppURL(raw); !errors.Is(err, ErrInvalidWhatsAppURL) || link.Canonical != "" || link.PhoneE164 != "" {
			t.Fatalf("ambiguous/nonofficial link accepted: %q", raw)
		}
	}
}
