// Okwhip modification, 2026-11-28: optional BM1 send identifiers and batching.
package okwhip

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/mail"
	"os"
	"regexp"
	"strings"
	"time"

	"billionmail-core/internal/service/public"
)

const FeatureFlag = "BILLIONMAIL_OKWHIP_BM1_ENABLED"
const IdempotencyWindow = 7 * 24 * time.Hour

// Only the literal true enables BM1. An explicitly set process value wins.
func Enabled() bool {
	if value, present := os.LookupEnv(FeatureFlag); present {
		return value == "true"
	}
	value, err := public.DockerEnv(FeatureFlag)
	return err == nil && value == "true"
}

var externalIDPattern = regexp.MustCompile(`^[A-Za-z0-9_.:-]+$`)

func ValidateExternalID(value string, required bool) error {
	if (!required && value == "") || (len(value) > 0 && len(value) <= 64 && externalIDPattern.MatchString(value)) {
		return nil
	}
	return errors.New("external_id must contain 1–64 letters, digits, underscores, dots, colons or hyphens")
}

type Item struct {
	Recipient  string            `json:"recipient"`
	ExternalID string            `json:"external_id"`
	Attribs    map[string]string `json:"attribs"`
}

type Identifiers struct {
	LogID      int64   `json:"log_id"`
	MessageID  string  `json:"message_id"`
	ExternalID *string `json:"external_id"`
}

type ItemResult struct {
	ExternalID string `json:"external_id"`
	OK         bool   `json:"ok"`
	Code       int    `json:"code"`
	LogID      int64  `json:"log_id,omitempty"`
	MessageID  string `json:"message_id,omitempty"`
	Error      string `json:"error,omitempty"`
}

// Validate the complete request before any item can reach the common send path.
func ValidateItems(items []Item) error {
	if len(items) < 1 || len(items) > 100 {
		return errors.New("items must contain 1–100 recipients")
	}
	for _, item := range items {
		if err := ValidateExternalID(item.ExternalID, true); err != nil {
			return err
		}
		address, err := mail.ParseAddress(item.Recipient)
		if err != nil || address.Address != item.Recipient || strings.ContainsAny(item.Recipient, "\r\n") {
			return errors.New("each recipient must be a plain email address")
		}
	}
	return nil
}

func SendMany(ctx context.Context, items []Item, send func(context.Context, Item) ItemResult) ([]ItemResult, error) {
	if err := ValidateItems(items); err != nil {
		return nil, err
	}
	results := make([]ItemResult, 0, len(items))
	for _, item := range items {
		result := send(ctx, item)
		result.ExternalID = item.ExternalID
		results = append(results, result)
	}
	return results, nil
}

// Raw API keys never leave the caller's request scope or enter idempotency rows.
func KeyFingerprint(apiKey string) string {
	digest := sha256.Sum256([]byte(apiKey))
	return hex.EncodeToString(digest[:])
}
