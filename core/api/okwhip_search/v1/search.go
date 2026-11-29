package v1

import "github.com/gogf/gf/v2/frame/g"

type StartReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/search/start" method:"post" tags:"找客研究" summary:"按关键词与参数筛选本地候选池"`
}
type GetReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/search/get" method:"post" tags:"找客研究" summary:"读取筛选运行快照"`
}
type ResultsReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/search/results" method:"post" tags:"找客研究" summary:"读取有界筛选结果页"`
}
type ProviderStatusReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/search/provider_status" method:"post" tags:"找客研究" summary:"读取外部搜索配置状态"`
}
type DiscoverReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/search/discover" method:"post" tags:"找客研究" summary:"创建外部关键词发现任务"`
}
type DiscoveryGetReq struct {
	g.Meta `path:"/okwhip/v1/sourcing/search/discovery_get" method:"post" tags:"找客研究" summary:"读取外部发现任务"`
}
