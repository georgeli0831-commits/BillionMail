package agenthttp

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
)

// Go owns the catalog and its closed input schemas. Transports forward these unchanged.
type Tool struct {
	Name        string                 `json:"name"`
	Description string                 `json:"description"`
	InputSchema map[string]interface{} `json:"inputSchema"`
	Annotations map[string]interface{} `json:"annotations"`
}

func object(properties map[string]interface{}, required ...string) map[string]interface{} {
	schema := map[string]interface{}{"type": "object", "properties": properties, "additionalProperties": false}
	if len(required) > 0 {
		schema["required"] = required
	}
	return schema
}
func text(min, max int) map[string]interface{} {
	return map[string]interface{}{"type": "string", "minLength": min, "maxLength": max}
}
func integer(min, max int64) map[string]interface{} {
	return map[string]interface{}{"type": "integer", "minimum": min, "maximum": max}
}
func times(task bool) map[string]interface{} {
	properties := map[string]interface{}{"start_time": integer(0, 4102444800), "end_time": integer(0, 4102444800)}
	if task {
		properties["task_id"] = integer(1, 2147483647)
		return object(properties, "task_id")
	}
	return object(properties)
}

func Tools() []Tool {
	read := map[string]interface{}{"readOnlyHint": true, "destructiveHint": false, "openWorldHint": false}
	tools := []Tool{
		{Name: string(authz.SuppressionCheck), Description: "检查一个明确邮箱是否被禁止联系；不列出客户或整个名单。", InputSchema: object(map[string]interface{}{"recipient": text(1, 320)}, "recipient"), Annotations: read},
		{Name: string(authz.SuppressionAdd), Description: "添加禁止联系规则；需要原因和幂等操作编号。不能移出、导入或发送邮件。", InputSchema: object(map[string]interface{}{"kind": map[string]interface{}{"type": "string", "enum": []string{"email", "domain"}}, "value": text(1, 320), "reason": text(1, 500), "idempotency_key": text(8, 128)}, "kind", "value", "reason", "idempotency_key"), Annotations: map[string]interface{}{"readOnlyHint": false, "destructiveHint": false, "idempotentHint": true, "openWorldHint": false}},
		{Name: string(authz.TaskOverview), Description: "读取营销汇总。默认近七天，单次时间范围最多31天；不返回收件人。", InputSchema: times(false), Annotations: read},
		{Name: string(authz.APIOverviewStats), Description: "读取API发送汇总。默认近七天，单次最多31天；查询失败明确报错。", InputSchema: times(false), Annotations: read},
		{Name: string(authz.TaskSendCountSummary), Description: "读取已知任务的发送总数、速率和禁发拦截数，不返回分钟明细或收件人。", InputSchema: times(true), Annotations: read},
	}
	if authz.MailHealthAvailable() {
		tools = append(tools, Tool{
			Name: string(authz.MailHealthSummary), Description: "按通道和发件邮箱读取今日用量、上限、近七天退信率、退订率、回复数及暂停原因。比率为百分数，无发送记录时为 null。不返回收件人。",
			InputSchema: object(map[string]any{}), Annotations: read,
		})
	}
	if authz.DraftAuthoringAvailable() {
		tools = append(tools, draftTools()...)
	}
	if authz.CustomerAuditMCPAvailable() {
		tools = append(tools, customerAuditTools()...)
		if authz.CustomerAuditExecAvailable() {
			tools = append(tools, customerAuditExecTools()...)
		}
	}
	if sourcing.Enabled() {
		tools = append(tools, sourcingTools()...)
	}
	if sourcingsearch.Enabled() {
		tools = append(tools, searchTools()...)
	}
	if authz.LocalSearchAvailable() {
		tools = append(tools, localSearchTools()...)
	}
	if sourcingai.Enabled() {
		tools = append(tools, aiTools()...)
	}
	if authz.WhatsAppAvailable() {
		tools = append(tools, whatsappTools()...)
	}
	if authz.WhatsAppAcquisitionAvailable() {
		tools = append(tools, acquisitionTools()...)
	}
	return tools
}
