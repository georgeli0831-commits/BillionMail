package sourcingsearch

import (
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
)

type LocalSearchPreview struct {
	BatchID            int64               `json:"batch_id,omitempty"`
	BatchName          string              `json:"batch_name,omitempty"`
	Results            []LocalSearchResult `json:"results"`
	RequestsUsed       int                 `json:"requests_used"`
	Ephemeral          bool                `json:"ephemeral"`
	ExcludedResults    int                 `json:"excluded_results"`
	Provider           string              `json:"provider"`
	ProviderStatus     string              `json:"provider_status"`
	UnsupportedFilters []string            `json:"unsupported_filters"`
	ContactChannel     string              `json:"contact_channel"`
}

// PreviewLocalSearch has no Store/DB dependency, queue, log or save operation.
// It is an explicit, single-page request whose output only lives in the response.
func PreviewLocalSearch(ctx context.Context, input BraveQuery) (LocalSearchPreview, error) {
	if !brokerhttp.Enabled() {
		return LocalSearchPreview{}, errLocalConfig
	}
	config, err := localBraveConfig()
	if err != nil {
		return LocalSearchPreview{}, err
	}
	return previewSearch(ctx, input, NewBraveClient(config, nil))
}

func previewSearch(ctx context.Context, input BraveQuery, client *BraveClient) (LocalSearchPreview, error) {
	result := LocalSearchPreview{Results: []LocalSearchResult{}, Ephemeral: true, Provider: "brave", ProviderStatus: "completed", UnsupportedFilters: []string{}, ContactChannel: "any"}
	if input.Count < 1 || input.Count > braveLocalPreviewMax || input.Offset != 0 || !validBraveQuery(input) {
		return result, &sourcing.ValidationError{Message: "Brave 临时搜索限单页 1–20 条，请核对关键词、国家和语言参数"}
	}
	page, err := client.search(ctx, input, false)
	result.RequestsUsed = page.RequestsUsed
	if err != nil {
		return result, err
	}
	for _, row := range page.Results {
		// Search snippets are unverified. Discard explicit unsuitable-channel
		// mentions conservatively; never promote a snippet into a stored fact.
		evidence := []sourcing.Evidence{{EvidenceInput: sourcing.EvidenceInput{
			Field: "products", Value: row.Title + " " + row.Description, Label: "fact",
		}}}
		if sourcing.HasExplicitMisuseEvidence(evidence) {
			result.ExcludedResults++
			continue
		}
		result.Results = append(result.Results, LocalSearchResult{URL: row.URL, Title: row.Title, Description: row.Description, Contacts: searchContacts(row.URL, row.Title+" "+row.Description)})
	}
	return result, nil
}
