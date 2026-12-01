package agenthttp

import (
	"billionmail-core/internal/service/okwhip/acquisitionconsole"
	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"encoding/json"
	"github.com/gogf/gf/v2/database/gdb"
)

func executeAcquisition(ctx context.Context, db gdb.DB, p authz.Principal, call agent.Call, action authz.Action, raw json.RawMessage) (any, bool, error) {
	return acquisitionconsole.Execute(ctx, db, p, action, raw, func(ctx context.Context, tx gdb.TX, result any) error {
		return finishCall(ctx, tx, p, action, call, "sha256:"+hash(result))
	})
}
func acquisitionTools() []Tool {
	items := []struct {
		action      authz.Action
		description string
		args        any
		read        bool
	}{
		{authz.WhatsAppAcquisitionStart, "按已保存公司、关键词、地区、行业及渠道参数生成有界获客建议快照；仅记录筛选，不创建身份、不联系客户。", acquisitionconsole.StartArgs{}, false},
		{authz.WhatsAppAcquisitionGet, "读取WhatsApp获客筛选快照与真实计数、未知项和截断提示；公开号码不等于许可。", acquisitionconsole.GetArgs{}, true},
		{authz.WhatsAppAcquisitionResults, "分页读取获客建议、未核实联系方式来源、已有人工身份与跟进状态；不能转入或发送。", acquisitionconsole.ResultsArgs{}, true},
	}
	tools := []Tool{}
	for _, item := range items {
		tools = append(tools, Tool{Name: string(item.action), Description: item.description, InputSchema: acquisitionSchema(item.args), Annotations: map[string]any{"readOnlyHint": item.read, "destructiveHint": false, "idempotentHint": !item.read, "openWorldHint": false}})
	}
	return tools
}
