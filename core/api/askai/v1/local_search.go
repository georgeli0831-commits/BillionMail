package v1

import (
	"billionmail-core/utility/types/api_v1"
	"github.com/gogf/gf/v2/frame/g"
)

type LocalSearchGetReq struct {
	g.Meta   `path:"/askai/local_search/get_config" method:"post" tags:"AskAi" summary:"read local search configuration without credentials"`
	Provider string `json:"provider"`
}
type LocalSearchSetReq struct {
	g.Meta   `path:"/askai/local_search/set_config" method:"post" tags:"AskAi" summary:"save encrypted local search configuration"`
	Enabled  bool   `json:"enabled"`
	APIKey   string `json:"apiKey"`
	Provider string `json:"provider"`
}
type LocalSearchPreviewReq struct {
	RequestID      string `json:"request_id"`
	g.Meta         `path:"/askai/local_search/preview" method:"post" tags:"AskAi" summary:"ephemeral local search, without database persistence"`
	Query          string `json:"query"`
	Count          int    `json:"count"`
	Country        string `json:"country"`
	SearchLang     string `json:"search_lang"`
	Provider       string `json:"provider"`
	Domain         string `json:"domain"`
	ContactChannel string `json:"contact_channel"`
}
type LocalSearchRes struct{ api_v1.StandardRes }
