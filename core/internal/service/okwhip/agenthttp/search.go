package agenthttp

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
)

func searchTools() []Tool {
	items := []struct {
		action      authz.Action
		description string
		args        any
		read        bool
	}{
		{authz.SourcingSearchStart, "按保存策略版本和完整关键词/筛选参数检索本地导入池；保存不可变运行快照并解释命中、未知及不支持条件。不执行公网或AI查询。", sourcingconsole.SearchStartArgs{}, false},
		{authz.SourcingSearchGet, "读取本地筛选运行的策略版本、真实条件、数量及限额使用。", sourcingconsole.SearchGetArgs{}, true},
		{authz.SourcingSearchResults, "按服务端签名游标读取筛选结果；最多50条，未知记录单独显示。", sourcingconsole.SearchResultsArgs{}, true},
		{authz.SourcingSearchProviderStatus, "读取外部搜索是否配置以及是否确认存储权利；不返回密钥、不执行搜索。", sourcingconsole.EmptyArgs{}, true},
		{authz.SourcingSearchDiscover, "按关键词和可支持的筛选参数创建外部发现任务。须配置搜索API和存储权利；结果不是公司事实，不自动导入、审批或发信。", sourcingconsole.SearchDiscoverArgs{}, false},
		{authz.SourcingSearchDiscoveryGet, "读取外部发现任务及提供方结果；明确不支持条件、请求预算及不确定计费。", sourcingconsole.SearchGetArgs{}, true},
	}
	result := []Tool{}
	for _, item := range items {
		result = append(result, Tool{Name: string(item.action), Description: item.description, InputSchema: sourcingconsole.ArgumentSchema(item.args), Annotations: map[string]any{"readOnlyHint": item.read, "destructiveHint": false, "idempotentHint": !item.read, "openWorldHint": item.action == authz.SourcingSearchDiscover}})
	}
	return result
}
