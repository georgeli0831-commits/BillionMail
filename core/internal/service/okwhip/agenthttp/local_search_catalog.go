package agenthttp

import "billionmail-core/internal/service/okwhip/customerbatch"

import "billionmail-core/internal/service/okwhip/authz"

func localSearchTools() []Tool {
	provider := map[string]any{"type": "string", "enum": []string{"brave", "serper", "tavily", "exa", "hunter"}}
	tools := []Tool{
		{Name: string(authz.SourcingSearchConfigStatus), Description: "只读五家搜索供应商的脱敏配置与本客户端本系统日限额。零提供方网络请求；不返回Key，不代表供应商账号余额。", InputSchema: object(map[string]any{"provider": provider}), Annotations: map[string]any{"readOnlyHint": true, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}},
		{Name: string(authz.SourcingSearchPreview), Description: "用户明确选择供应商并确认后，单次临时搜索Brave最多20条，其他最多10条（Hunter须domain）。可能计费、非幂等，无自动重试；request_id重复拒绝。只返回未核验来源，不存公司/联系人/结果，不创建队列或发送。整体最多6秒，取消后计费未知。", InputSchema: object(map[string]any{
			"provider": provider, "query": text(1, customerbatch.MaxQueryRunes), "domain": text(1, 253), "count": integer(1, 20), "country": text(2, 2), "search_lang": text(1, 16),
			"contact_channel": map[string]any{"type": "string", "enum": []string{"any", "email", "whatsapp"}},
			"request_id":      map[string]any{"type": "string", "minLength": 8, "maxLength": 128, "pattern": "^[A-Za-z0-9_-]+$"}, "confirm": map[string]any{"type": "boolean", "const": true},
		}, "provider", "count", "request_id", "confirm"), Annotations: map[string]any{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": false, "openWorldHint": true}},
	}
	tools[1].InputSchema["allOf"] = []any{map[string]any{
		"if":   map[string]any{"properties": map[string]any{"provider": map[string]any{"const": "brave"}}},
		"then": map[string]any{"properties": map[string]any{"count": integer(1, 20)}},
		"else": map[string]any{"properties": map[string]any{"count": integer(1, 10)}},
	}}
	return tools
}
