package sourcing

import (
	"golang.org/x/text/unicode/norm"
	"strings"
	"unicode"
)

type TaxonomyLabel struct {
	ID        int64  `json:"id"`
	Version   int    `json:"version"`
	Kind      string `json:"kind"`
	Label     string `json:"label"`
	Status    string `json:"status"`
	CreatedAt int64  `json:"created_at"`
	UpdatedAt int64  `json:"updated_at"`
}

type TaxonomyPage struct {
	List  []TaxonomyLabel `json:"list"`
	Total int             `json:"total"`
}

// TaxonomyKey is a comparison key, not a replacement for the displayed label
// or an assertion that a business classification has been verified.
func TaxonomyKey(value string) string {
	return strings.ToLower(strings.Join(strings.Fields(norm.NFKC.String(value)), " "))
}

func taxonomyLabel(value string) (string, string, error) {
	label := strings.Join(strings.Fields(norm.NFKC.String(value)), " ")
	if !bounded(label, 1, 100) || strings.IndexFunc(label, unicode.IsControl) >= 0 {
		return "", "", invalid("label must contain 1–100 characters")
	}
	return label, TaxonomyKey(label), nil
}

func taxonomyKind(kind string) bool { return oneOf(kind, "company_type", "industry", "product") }
