package webhook

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
)

func TestBM2SignatureIndependentVector(t *testing.T) {
	// Independently generated with Python hmac.new(..., hashlib.sha256).
	secret := []byte("0123456789abcdef0123456789abcdef")
	body := []byte("{\"schema\":1, \"recipient\":\"café@example.invalid\"}\n")
	want := "t=1700000000,v1=b2043f087ea45ba5d39c84e3d3e732393af4f5d05ac1f3a74dce7eee0e38fc1f"
	if got := signature(secret, body, 1700000000); got != want {
		t.Fatalf("got %s", got)
	}
	if signature(secret, body[:len(body)-1], 1700000000) == want {
		t.Fatal("newline lost")
	}
}

// receiverFixture follows the receiving contract, including constant-time MAC
// comparison and event-ID dedupe. It is a test receiver, not a new API.
type receiverFixture struct {
	secret []byte
	seen   map[string]bool
}

func (r *receiverFixture) accept(header, id string, body []byte, now int64) bool {
	parts := strings.Split(header, ",")
	if len(parts) != 2 || !strings.HasPrefix(parts[0], "t=") || !strings.HasPrefix(parts[1], "v1=") {
		return false
	}
	t, err := strconv.ParseInt(strings.TrimPrefix(parts[0], "t="), 10, 64)
	if err != nil || t < now-300 || t > now+300 {
		return false
	}
	provided, err := hex.DecodeString(strings.TrimPrefix(parts[1], "v1="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, r.secret)
	_, _ = mac.Write([]byte(strconv.FormatInt(t, 10) + "."))
	_, _ = mac.Write(body)
	if !hmac.Equal(provided, mac.Sum(nil)) || r.seen[id] {
		return false
	}
	r.seen[id] = true
	return true
}

func TestBM2ReceiverReplayWindowAndDedupe(t *testing.T) {
	secret := []byte(strings.Repeat("s", 32))
	body := []byte("{\"x\":1}\n")
	for _, offset := range []int64{-301, -300, 0, 300, 301} {
		r := receiverFixture{secret: secret, seen: map[string]bool{}}
		header := signature(secret, body, 1700000000+offset)
		if got := r.accept(header, "event", body, 1700000000); got != (offset >= -300 && offset <= 300) {
			t.Fatal(offset)
		}
		if r.accept(header, "event", body, 1700000000) {
			t.Fatal("duplicate accepted")
		}
	}
	r := receiverFixture{secret: secret, seen: map[string]bool{}}
	if r.accept(signature(secret, body, 1700000000), "event", []byte("{\"x\":2}"), 1700000000) {
		t.Fatal("modified body accepted")
	}
}
