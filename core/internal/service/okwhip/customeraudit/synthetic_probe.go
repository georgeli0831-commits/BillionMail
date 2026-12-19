package customeraudit

import (
	"context"
	"net/http"

	"billionmail-core/internal/service/askai"
	"billionmail-core/internal/service/brokerhttp"
)

// ProbeDuplicate checks the actual model request and evidence validation for
// two artificial records, with no run, database, application or persistence.
func ProbeDuplicate(ctx context.Context, model string) bool {
	if ctx.Err() != nil || !brokerhttp.Enabled() || !askai.SyntheticDeepSeekReady(model) {
		return false
	}
	cfg, err := loadModel("deepseek", model)
	if err != nil {
		return false
	}
	client, err := newModelClient(cfg.BaseURL)
	if err != nil {
		return false
	}
	return probeDuplicate(ctx, client, cfg)
}

func probeDuplicate(ctx context.Context, client *http.Client, cfg modelConfig) bool {
	f := Finding{
		Kind: "company", KeyType: "name", Reasons: []string{"Matching company name and registration code"},
		Members: []Member{
			{ID: 1, Summary: map[string]any{"name": "Synthetic Apricot Bakery", "registration_code": "SAMPLE-BAKERY"}},
			{ID: 2, Summary: map[string]any{"name": "Synthetic Apricot Bakery", "registration_code": "SAMPLE-BAKERY"}},
		},
	}
	out, usage, err := (&Store{}).askModel(ctx, client, cfg, f, reservation(f))
	return err == nil && usage.Known && out.Decision == "same_entity"
}
