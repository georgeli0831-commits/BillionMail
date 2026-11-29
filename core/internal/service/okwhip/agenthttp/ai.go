package agenthttp

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
)

func aiTools() []Tool {
	items := []struct {
		action         authz.Action
		description    string
		args           any
		read, external bool
	}{
		{authz.SourcingAIStart, "按策略与关键词参数创建有界研判任务。screen仅本地规则；research使用已配置模型和受保护公开网页，可能消耗服务额度。不会审批或发送。", sourcingconsole.AIStartArgs{}, false, true},
		{authz.SourcingAIGet, "读取已知研判任务的真实状态、版本和预算。", sourcingconsole.SearchGetArgs{}, true, false},
		{authz.SourcingAIResult, "读取本客户端研判结果，分别显示严格筛选、三项评分、引文与未知项。", sourcingconsole.SearchGetArgs{}, true, false},
		{authz.SourcingAICancel, "取消本客户端研判任务后续研究；已发生的服务调用及证据不回滚。需要当前版本及幂等编号。", sourcingconsole.AICancelArgs{}, false, false},
		{authz.SourcingAIMetadata, "读取现有模型配置是否可用，不包含凭证或服务地址；不发起模型请求。", sourcingconsole.EmptyArgs{}, true, false},
	}
	result := []Tool{}
	for _, item := range items {
		result = append(result, Tool{Name: string(item.action), Description: item.description, InputSchema: sourcingconsole.ArgumentSchema(item.args), Annotations: map[string]any{"readOnlyHint": item.read, "destructiveHint": false, "idempotentHint": !item.read, "openWorldHint": item.external}})
	}
	return result
}
