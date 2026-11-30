package sourcingsearch

import (
	"billionmail-core/internal/service/brokerhttp"
	"net/http"
	"os"
	"strings"
)

type BraveConfig struct {
	Enabled                bool
	APIKey                 string `json:"-"`
	StorageRightsConfirmed bool
	LocalConfigError       bool `json:"-"`
}

type BraveQuery struct {
	Query      string `json:"query"`
	Count      int    `json:"count"`
	Offset     int    `json:"offset"`
	Country    string `json:"country"`
	SearchLang string `json:"search_lang"`
	UILang     string `json:"ui_lang"`
	Freshness  string `json:"freshness"`
}

type BraveResult struct {
	URL         string `json:"url"`
	Title       string `json:"title"`
	Description string `json:"description"`
}

type BravePage struct {
	Results              []BraveResult `json:"results"`
	MoreResultsAvailable bool          `json:"more_results_available"`
	NextOffset           *int          `json:"next_offset"`
	SkippedResults       int           `json:"skipped_results"`
	RequestsUsed         int           `json:"requests_used"`
	QueryAltered         bool          `json:"query_altered"`
}

type BraveStatus struct {
	Provider               string `json:"provider"`
	Enabled                bool   `json:"enabled"`
	Configured             bool   `json:"configured"`
	StorageRightsConfirmed bool   `json:"storage_rights_confirmed"`
	State                  string `json:"state"`
}

type BraveClient struct {
	config   BraveConfig
	client   *http.Client
	endpoint string
}

func BraveConfigFromEnv() BraveConfig {
	if brokerhttp.Enabled() {
		value, err := localBraveConfig()
		if err != nil {
			return BraveConfig{LocalConfigError: true}
		}
		return value
	}
	return BraveConfig{Enabled: os.Getenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_ENABLED") == "true", APIKey: os.Getenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_API_KEY"), StorageRightsConfirmed: os.Getenv("BILLIONMAIL_OKWHIP_SEARCH_BRAVE_STORAGE_RIGHTS_CONFIRMED") == "true"}
}

func (b *BraveClient) Status() BraveStatus {
	status := BraveStatus{Provider: "brave", State: "not_configured"}
	if b == nil {
		return status
	}
	if b.config.LocalConfigError {
		status.State = "configuration_error"
		return status
	}
	status.Enabled = b.config.Enabled && Enabled()
	status.Configured = status.Enabled && strings.TrimSpace(b.config.APIKey) != ""
	status.StorageRightsConfirmed = b.config.StorageRightsConfirmed
	if status.Configured {
		status.State = "storage_rights_required"
		if status.StorageRightsConfirmed {
			status.State = "configured"
		}
	}
	return status
}
