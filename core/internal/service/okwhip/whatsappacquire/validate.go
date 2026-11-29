package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
)

func invalid(message string) error { return &sourcing.ValidationError{Message: message} }
func encoded(value any) string     { result, _ := json.Marshal(value); return string(result) }
func digest(value any) string {
	hash := sha256.Sum256([]byte(encoded(value)))
	return hex.EncodeToString(hash[:])
}
func randomHex(size int) (string, error) {
	value := make([]byte, size)
	_, err := rand.Read(value)
	return hex.EncodeToString(value), err
}
func oneOf(value string, options ...string) bool {
	for _, option := range options {
		if value == option {
			return true
		}
	}
	return false
}

func normalize(input StartInput) StartInput {
	for _, field := range []*string{&input.ChannelFilters.Availability, &input.ChannelFilters.Provenance, &input.ChannelFilters.Identity, &input.ChannelFilters.Followup} {
		if *field == "" {
			*field = "any"
		}
	}
	for _, values := range []*[]string{&input.Filters.Countries, &input.Filters.States, &input.Filters.CompanyTypes, &input.Filters.Industries, &input.Filters.SizeBands, &input.Filters.Purchase.Products, &input.Filters.Purchase.HSCodes} {
		if *values == nil {
			*values = []string{}
		}
	}
	for _, values := range []*[]sourcing.Keyword{&input.Filters.IncludeAll, &input.Filters.IncludeAny, &input.Filters.Exclude} {
		if *values == nil {
			*values = []sourcing.Keyword{}
		}
	}
	return input
}
func validInput(input StartInput, limit int, actor sourcing.Actor) error {
	if input.StrategyID <= 0 || input.StrategyVersion < 1 || limit < 1 || limit > 50 || actor.ID <= 0 || len(actor.Label) < 1 || len(actor.Label) > 384 || len(actor.Source) < 1 || len(actor.Source) > 96 || len(actor.IdempotencyKey) < 8 || len(actor.IdempotencyKey) > 128 || strings.TrimSpace(actor.IdempotencyKey) != actor.IdempotencyKey {
		return invalid("invalid acquisition strategy, pagination or trusted actor")
	}
	c := input.ChannelFilters
	if !oneOf(c.Availability, "any", "whatsapp_link", "phone_only", "missing") || !oneOf(c.Provenance, "any", "sourced", "missing") || !oneOf(c.Identity, "any", "linked", "unlinked") || !oneOf(c.Followup, "any", "open", "overdue", "none") {
		return invalid("invalid WhatsApp channel filters")
	}
	return sourcing.ValidateFilters(input.Filters)
}
