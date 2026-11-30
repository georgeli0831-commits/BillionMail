package v1

import (
	"billionmail-core/utility/types/api_v1"
	"github.com/gogf/gf/v2/frame/g"
)

type LocalSearchGetReq struct {
	g.Meta `path:"/askai/local_search/get_config" method:"post" tags:"AskAi" summary:"read local search configuration without credentials"`
}
type LocalSearchSetReq struct {
	g.Meta                 `path:"/askai/local_search/set_config" method:"post" tags:"AskAi" summary:"save encrypted local search configuration"`
	Enabled                bool   `json:"enabled"`
	APIKey                 string `json:"apiKey"`
	StorageRightsConfirmed bool   `json:"storageRightsConfirmed"`
}
type LocalSearchRes struct{ api_v1.StandardRes }
