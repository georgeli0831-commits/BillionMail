package sourcingsearch

import (
	"billionmail-core/internal/service/askai"
	"errors"
	"path/filepath"
	"strings"
)

type LocalProviderQuery struct {
	Provider       string `json:"provider"`
	Query          string `json:"query"`
	Domain         string `json:"domain"`
	Count          int    `json:"count"`
	Country        string `json:"country"`
	SearchLang     string `json:"search_lang"`
	ContactChannel string `json:"contact_channel"`
}

type LocalSearchContact struct {
	Channel        string   `json:"channel"`
	Value          string   `json:"value"`
	Status         string   `json:"status"`
	ProviderStatus string   `json:"provider_status,omitempty"`
	Provenance     string   `json:"provenance,omitempty"`
	Sources        []string `json:"sources"`
}

type LocalSearchResult struct {
	URL         string               `json:"url"`
	Title       string               `json:"title"`
	Description string               `json:"description"`
	Contacts    []LocalSearchContact `json:"contacts,omitempty"`
}

func localProviderName(values []string) (string, error) {
	name := "brave"
	if len(values) > 1 {
		return "", errLocalConfig
	}
	if len(values) == 1 && values[0] != "" {
		name = values[0]
	}
	switch name {
	case "brave", "serper", "tavily", "exa", "hunter":
		return name, nil
	}
	return "", errors.New("不支持的搜索供应商")
}

func localProviderPath(name string) string {
	if name == "brave" {
		return localSearchPath()
	}
	return filepath.Join(askai.SUPPLIER_CONFIG_PATH, ".local-search-"+name+".json")
}

func localProviderCredential(name string) (bool, string, error) {
	localConfigLock.Lock()
	defer localConfigLock.Unlock()
	value, err := readLocalSearch(name)
	if err != nil {
		return false, "", err
	}
	if value.Key == "" {
		return value.Enabled, "", nil
	}
	key, err := askai.DecryptLocalSecret(value.Key)
	if err != nil {
		return false, "", errLocalConfig
	}
	if name != "brave" {
		prefix := name + ":"
		if !strings.HasPrefix(key, prefix) {
			return false, "", errLocalConfig
		}
		key = strings.TrimPrefix(key, prefix)
	}
	return value.Enabled, key, nil
}

func localProviderState(name string) (LocalSearchState, error) {
	enabled, key, err := localProviderCredential(name)
	if err != nil {
		return LocalSearchState{}, err
	}
	status := "not_configured"
	if enabled && key != "" {
		status = "configured"
	}
	return LocalSearchState{Provider: name, Enabled: enabled, HasAPIKey: key != "", Status: status}, nil
}
