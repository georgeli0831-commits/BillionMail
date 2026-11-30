package sourcingsearch

import (
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/sourcing"
	"context"
)

type LocalSearchPreview struct {
	Results         []BraveResult `json:"results"`
	RequestsUsed    int           `json:"requests_used"`
	Ephemeral       bool          `json:"ephemeral"`
	ExcludedResults int           `json:"excluded_results"`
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
	result := LocalSearchPreview{Results: []BraveResult{}, Ephemeral: true}
	if input.Count < 1 || input.Count > 10 || input.Offset != 0 || !validBraveQuery(input) {
		return result, &sourcing.ValidationError{Message: "临时搜索限单页 1–10 条，请核对关键词、国家和语言参数"}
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
		result.Results = append(result.Results, row)
	}
	return result, nil
}
