package sourcingsearch

import (
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

func localResponseError() error { return errors.New("搜索供应商响应结构无效") }

func parseLocalProvider(input LocalProviderQuery, raw []byte) ([]LocalSearchResult, error) {
	rows := []LocalSearchResult{}
	switch input.Provider {
	case "serper":
		var value struct {
			Organic []struct {
				Link    string `json:"link"`
				Title   string `json:"title"`
				Snippet string `json:"snippet"`
			} `json:"organic"`
		}
		if json.Unmarshal(raw, &value) != nil || value.Organic == nil || len(value.Organic) > 100 {
			return nil, localResponseError()
		}
		for _, row := range value.Organic {
			rows = append(rows, LocalSearchResult{URL: row.Link, Title: row.Title, Description: row.Snippet})
		}
	case "tavily":
		var value struct {
			Results []struct {
				URL     string `json:"url"`
				Title   string `json:"title"`
				Content string `json:"content"`
			} `json:"results"`
		}
		if json.Unmarshal(raw, &value) != nil || value.Results == nil || len(value.Results) > 100 {
			return nil, localResponseError()
		}
		for _, row := range value.Results {
			rows = append(rows, LocalSearchResult{URL: row.URL, Title: row.Title, Description: row.Content})
		}
	case "exa":
		var value struct {
			Results []struct {
				URL        string   `json:"url"`
				Title      string   `json:"title"`
				Highlights []string `json:"highlights"`
			} `json:"results"`
		}
		if json.Unmarshal(raw, &value) != nil || value.Results == nil || len(value.Results) > 100 {
			return nil, localResponseError()
		}
		for _, row := range value.Results {
			rows = append(rows, LocalSearchResult{URL: row.URL, Title: row.Title, Description: strings.Join(row.Highlights, " ")})
		}
	case "hunter":
		return parseHunter(input, raw)
	default:
		return nil, errLocalConfig
	}
	result := []LocalSearchResult{}
	seen := map[string]bool{}
	for _, row := range rows {
		link, valid := cleanResultURL(row.URL)
		if !valid || seen[link] || len(result) >= input.Count {
			continue
		}
		seen[link] = true
		row.URL = link
		row.Title = clip(row.Title, 200)
		row.Description = clip(row.Description, 500)
		row.Contacts = searchContacts(row.URL, row.Title+" "+row.Description)
		result = append(result, row)
	}
	return result, nil
}

func sourceURI(value string) bool {
	if len(value) > 2048 || strings.ContainsAny(value, "\\\r\n\x00") {
		return false
	}
	u, err := url.Parse(value)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || (u.Port() != "" && u.Port() != "443" && u.Port() != "80") {
		return false
	}
	_, err = hunterDomain(u.Hostname())
	return err == nil
}

func parseHunter(input LocalProviderQuery, raw []byte) ([]LocalSearchResult, error) {
	var value struct {
		Data struct {
			Domain       string `json:"domain"`
			Organization string `json:"organization"`
			Emails       []struct {
				Value      string `json:"value"`
				Provenance string `json:"provenance"`
				Sources    []struct {
					URI string `json:"uri"`
				} `json:"sources"`
				Verification struct {
					Status string `json:"status"`
				} `json:"verification"`
			} `json:"emails"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &value) != nil || value.Data.Emails == nil || len(value.Data.Emails) > 100 {
		return nil, localResponseError()
	}
	if value.Data.Domain == "" && len(value.Data.Emails) == 0 {
		return []LocalSearchResult{}, nil
	}
	if !strings.EqualFold(value.Data.Domain, input.Domain) {
		return nil, localResponseError()
	}
	contacts := []LocalSearchContact{}
	seen := map[string]bool{}
	for _, row := range value.Data.Emails {
		if len(contacts) >= input.Count || row.Provenance != "found" || !foundEmailValue(row.Value) || seen[row.Value] {
			continue
		}
		emailDomain := strings.ToLower(strings.SplitN(row.Value, "@", 2)[1])
		if emailDomain != input.Domain && !strings.HasSuffix(emailDomain, "."+input.Domain) {
			continue
		}
		sources := []string{}
		for _, source := range row.Sources {
			if sourceURI(source.URI) && len(sources) < 10 {
				sources = append(sources, source.URI)
			}
		}
		// Only emails with recorded sources qualify as found. No pattern guess,
		// Email Finder or email-verifier request is made by this adapter.
		if len(sources) == 0 {
			continue
		}
		seen[row.Value] = true
		contacts = append(contacts, LocalSearchContact{Channel: "email", Value: row.Value, Status: "provider_reported", Provenance: "found", ProviderStatus: clip(row.Verification.Status, 40), Sources: sources})
	}
	if len(contacts) == 0 {
		return []LocalSearchResult{}, nil
	}
	title := clip(value.Data.Organization, 200)
	if title == "" {
		title = input.Domain
	}
	return []LocalSearchResult{{URL: "https://" + input.Domain, Title: title, Description: "供应商已找到的公开邮箱；状态由Hunter报告，未在本系统验证", Contacts: contacts}}, nil
}
