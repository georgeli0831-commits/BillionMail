package outreachsmtp

import (
	"bytes"
	"context"
	"encoding/base64"
	"net"
	"net/mail"
	"strings"
	"testing"
)

func TestAmandaTrackingWire(t *testing.T) {
	m := amandaFixture(t)
	m.Design = imageLetter(DesignBlock{Kind: "whatsapp", Text: "Ask us", Href: contactLink}, DesignBlock{Kind: "video", Text: "Demo", Href: filmLink, Src: "https://media.example.com/test.png"})
	original := designHTML(m, m.Reference, AmandaFooter(m.UnsubscribeURL))
	if strings.Contains(original, trackingPrefix) || strings.Contains(original, AmandaTrackingNotice) {
		t.Fatal("default must not track")
	}
	open := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{123}, 32))
	click := base64.RawURLEncoding.EncodeToString(bytes.Repeat([]byte{56}, 32))
	m.Tracking = &AmandaTracking{Open: open, Clicks: map[int]string{1: click}}
	cert, roots := fixtureCertificate(t, "smtp.qiye.aliyun.com")
	wire := make(chan []byte, 1)
	dial := func(context.Context, string, string) (net.Conn, error) {
		client, server := net.Pipe()
		go func() { wire <- amandaTLSSink(server, cert, false) }()
		return client, nil
	}
	if err := sendAmanda(context.Background(), dial, m, roots); err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(<-wire))
	if err != nil || msg.Header.Get("List-Unsubscribe") != "<"+m.UnsubscribeURL+">" {
		t.Fatal("unsubscribe changed")
	}
	alt := partReader(t, msg.Header.Get("Content-Type"), "multipart/alternative", msg.Body)
	plain, _ := readDesignPart(t, alt, "text/plain; charset=utf-8")
	rich, _ := readDesignPart(t, alt, "text/html; charset=utf-8")
	if !strings.Contains(plain, contactLink) || strings.Contains(plain, trackingPrefix) || m.Design.Blocks[1].Href != contactLink {
		t.Fatal("tracking rewrote plaintext or reviewed design")
	}
	for _, fragment := range []string{`src="` + trackingPrefix + open + `"`, `href="` + trackingPrefix + click + `"`, `href="` + m.UnsubscribeURL + `"`, AmandaTrackingNotice, "https://media.example.com/kitchen?lang=en&amp;mode=short"} {
		if !strings.Contains(rich, fragment) {
			t.Fatal("missing HTML element")
		}
	}
	if strings.Contains(rich, contactLink) || strings.Count(rich, trackingPrefix) != 2 || strings.Contains(rich, m.To) {
		t.Fatal("unexpected public tracking data")
	}
	m.Tracking.Clicks[1] = click + `"`
	if _, err := renderEnvelope(m, true); err == nil {
		t.Fatal("bad token")
	}
	m.Tracking.Clicks = nil
	m.Design = nil
	if _, err := renderEnvelope(m, true); err == nil {
		t.Fatal("plain text tracking")
	}
}
