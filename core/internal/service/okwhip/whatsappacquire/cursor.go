package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"strconv"
	"strings"
)

func cursorMAC(id string, offset int, secret string) string {
	key, _ := hex.DecodeString(secret)
	mac := hmac.New(sha256.New, key)
	_, _ = mac.Write([]byte(id + ":" + strconv.Itoa(offset)))
	return hex.EncodeToString(mac.Sum(nil))
}

func makeCursor(id string, offset int, secret string) string {
	payload := id + ":" + strconv.Itoa(offset) + ":" + cursorMAC(id, offset, secret)
	return base64.RawURLEncoding.EncodeToString([]byte(payload))
}

func readCursor(id, cursor, secret string, total int) (int, error) {
	if cursor == "" {
		return 0, nil
	}
	invalid := func() (int, error) {
		return 0, &sourcing.ValidationError{Message: "invalid WhatsApp acquisition cursor"}
	}
	if len(cursor) > 256 || len(secret) != 64 {
		return invalid()
	}
	decoded, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return invalid()
	}
	parts := strings.Split(string(decoded), ":")
	if len(parts) != 3 || parts[0] != id {
		return invalid()
	}
	offset, err := strconv.Atoi(parts[1])
	if err != nil || offset < 0 || offset >= total || strconv.Itoa(offset) != parts[1] {
		return invalid()
	}
	if !hmac.Equal([]byte(parts[2]), []byte(cursorMAC(id, offset, secret))) {
		return invalid()
	}
	return offset, nil
}

func pageOf(run Run, hits []Hit, offset, limit int, secret string) Page {
	page := Page{Run: run, Hits: []Hit{}, Unknowns: []Hit{}, Total: run.Counts.Matched + run.Counts.Unknown}
	end := offset + limit
	if end > len(hits) {
		end = len(hits)
	}
	for _, hit := range hits[offset:end] {
		if hit.Classification == "matched" {
			page.Hits = append(page.Hits, hit)
		} else {
			page.Unknowns = append(page.Unknowns, hit)
		}
	}
	if end < page.Total {
		page.NextCursor = makeCursor(run.ID, end, secret)
	}
	return page
}
