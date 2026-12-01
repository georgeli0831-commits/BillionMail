package agenthttp

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/customerbatch"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
)

func sourcingTools() []Tool {
	items := []struct {
		action      authz.Action
		description string
		arguments   any
		read        bool
	}{
		{authz.SourcingBatchCompanies, "读取已保存批次关联的候选公司引用，临时搜索没有持久客户结果。", customerbatch.CompaniesInput{}, true},
		{authz.SourcingBatchesList, "按日期、来源、供应商和状态读取我方任务批次元数据；临时搜索结果不会保存。", customerbatch.ListInput{}, true},
		{authz.SourcingStrategiesList, "列出客户开发策略，最多50条。", sourcingconsole.ListArgs{}, true},
		{authz.SourcingStrategiesGet, "读取策略当前或指定不可变版本；version=0为当前。", sourcingconsole.GetArgs{}, true},
		{authz.SourcingStrategiesCreate, "创建开发策略和关键词/参数预设，不发送邮件。", sourcingconsole.StrategyCreateArgs{}, false},
		{authz.SourcingStrategiesUpdate, "按预期版本修改策略并保存新版本，不改变旧候选公司的来源版本。", sourcingconsole.StrategyUpdateArgs{}, false},
		{authz.SourcingCompaniesList, "查找候选公司，保留无邮箱的公司；最多50条。", sourcingconsole.CompanyListArgs{}, true},
		{authz.SourcingCompaniesGet, "读取候选公司的资料、事实/推断/未知证据、联系人和重复建议。", sourcingconsole.IDArgs{}, true},
		{authz.SourcingCompaniesCreate, "准备候选公司，不自动创建发信联系人。", sourcingconsole.CompanyCreateArgs{}, false},
		{authz.SourcingCompaniesUpdate, "按预期版本更新候选公司和货代/报关行身份。", sourcingconsole.CompanyUpdateArgs{}, false},
		{authz.SourcingCompaniesExclude, "按版本标记排除并记录原因；不删除公司。", sourcingconsole.ExcludeArgs{}, false},
		{authz.SourcingEvidenceAdd, "添加有来源和时间的事实、带依据的推断或未知记录。", sourcingconsole.EvidenceArgs{}, false},
		{authz.SourcingContactsAdd, "准备有来源和验证状态的联系人；不猜测邮箱，不发送邮件。", sourcingconsole.ContactArgs{}, false},
		{authz.SourcingImportPreview, "预览已解析的规范行及列映射，不接收文件、不写候选池。来源由服务端固定为mcp_rows，client_declared_sha256与file_name留空。", sourcingconsole.ImportPreviewArgs{}, true},
		{authz.SourcingImportCommit, "将最多1000条已解析规范行原子导入候选池，保留来源证据和重复建议；不审批入库、不发送。mcp_rows不接受文件。", sourcingconsole.ImportArgs{}, false},
	}
	tools := make([]Tool, 0, len(items))
	for _, item := range items {
		tools = append(tools, Tool{Name: string(item.action), Description: item.description, InputSchema: sourcingconsole.ArgumentSchema(item.arguments), Annotations: map[string]interface{}{"readOnlyHint": item.read, "destructiveHint": false, "idempotentHint": !item.read, "openWorldHint": false}})
	}
	return tools
}
