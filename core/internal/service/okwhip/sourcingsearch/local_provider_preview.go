package sourcingsearch

import (
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
	"errors"
	"strings"
	"time"
)

// PreviewLocalProvider is one explicit bounded request. It has no Store/DB,
// queue, fallback, enrichment, retry, verification or delivery operation.
func PreviewLocalProvider(ctx context.Context, input LocalProviderQuery) (LocalSearchPreview, error) {
	result := LocalSearchPreview{Results: []LocalSearchResult{}, Ephemeral: true, UnsupportedFilters: []string{}, ProviderStatus: "not_requested"}
	if !brokerhttp.Enabled() {
		return result, errLocalConfig
	}
	if !Enabled() {
		return result, ErrDisabled
	}
	if err := ValidateConfig(); err != nil {
		return result, err
	}
	provider, err := localProviderName([]string{input.Provider})
	if err != nil {
		return result, err
	}
	input.Provider = provider
	result.Provider = provider
	if input.ContactChannel == "" {
		input.ContactChannel = "any"
	}
	result.ContactChannel = input.ContactChannel
	if err = validateLocalQuery(input); err != nil {
		return result, err
	}
	if input.ContactChannel != "any" {
		result.UnsupportedFilters = append(result.UnsupportedFilters, "contact_channel_verification")
	}
	if provider == "hunter" && input.ContactChannel == "whatsapp" {
		result.UnsupportedFilters = append(result.UnsupportedFilters, "contact_channel")
	}
	if provider != "hunter" && input.Domain != "" {
		result.UnsupportedFilters = append(result.UnsupportedFilters, "domain")
	}
	if provider == "hunter" {
		input.Domain, err = hunterDomain(input.Domain)
		if err != nil {
			return result, err
		}
		if strings.TrimSpace(input.Query) != "" {
			result.UnsupportedFilters = append(result.UnsupportedFilters, "query")
		}
	}
	if provider == "tavily" || provider == "exa" || provider == "hunter" {
		if input.Country != "" {
			result.UnsupportedFilters = append(result.UnsupportedFilters, "country")
		}
		if input.SearchLang != "" {
			result.UnsupportedFilters = append(result.UnsupportedFilters, "search_lang")
		}
	}
	if provider == "brave" {
		query, e := contactIntent(input.Query, input.ContactChannel)
		if e != nil {
			return result, e
		}
		brave, e := PreviewLocalSearch(ctx, BraveQuery{Query: query, Count: input.Count, Country: input.Country, SearchLang: input.SearchLang})
		brave.ContactChannel = result.ContactChannel
		brave.UnsupportedFilters = result.UnsupportedFilters
		return brave, e
	}
	enabled, key, err := localProviderCredential(provider)
	if err != nil {
		return result, err
	}
	if !enabled || key == "" {
		return result, errors.New("请先保存并启用所选搜索供应商")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	result.RequestsUsed = 1
	rows, err := callLocalProvider(ctx, input, key)
	if err != nil {
		return result, err
	}
	if searchResultContainsSecret(rows, key) {
		return result, errors.New("搜索响应含敏感字段，已拒绝展示")
	}
	for _, row := range rows {
		evidence := []sourcing.Evidence{{EvidenceInput: sourcing.EvidenceInput{Field: "products", Value: row.Title + " " + row.Description, Label: "fact"}}}
		if sourcing.HasExplicitMisuseEvidence(evidence) {
			result.ExcludedResults++
			continue
		}
		result.Results = append(result.Results, row)
	}
	result.ProviderStatus = "completed"
	return result, nil
}

func searchResultContainsSecret(rows []LocalSearchResult, key string) bool {
	for _, row := range rows {
		values := []string{row.URL, row.Title, row.Description}
		for _, contact := range row.Contacts {
			values = append(values, contact.Value, contact.ProviderStatus)
			values = append(values, contact.Sources...)
		}
		for _, value := range values {
			if strings.Contains(value, key) {
				return true
			}
		}
	}
	return false
}
