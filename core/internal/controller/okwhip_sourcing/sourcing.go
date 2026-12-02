package okwhip_sourcing

import (
	v1 "billionmail-core/api/okwhip_sourcing/v1"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/console"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingai"
	"billionmail-core/internal/service/okwhip/sourcingconsole"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"billionmail-core/internal/service/okwhip/strictjson"
	"context"
	"errors"
	"github.com/gogf/gf/v2/frame/g"
	"net/http"
)

type ControllerV1 struct{}

func NewV1() *ControllerV1 { return &ControllerV1{} }

// Invoke lets separately feature-gated controllers share the same trusted UI
// adapter, role checks and bounded public error contract.
func Invoke(ctx context.Context, action authz.Action) (*v1.Response, error) {
	return invoke(ctx, action)
}

func invoke(ctx context.Context, action authz.Action) (*v1.Response, error) {
	request := g.RequestFromCtx(ctx)
	if request == nil {
		return nil, nil
	}
	if !sourcing.Enabled() {
		request.Response.WriteStatus(http.StatusNotFound)
		return nil, nil
	}
	if authz.IsSearchAction(action) && !sourcingsearch.Enabled() {
		request.Response.WriteStatus(http.StatusNotFound)
		return nil, nil
	}
	if authz.IsAIAction(action) && !sourcingai.Enabled() {
		request.Response.WriteStatus(http.StatusNotFound)
		return nil, nil
	}
	if request.GetCtxVar("accountId").Int64() <= 0 || !authz.HasRole(request.GetCtxVar("roles").Strings(), "admin") {
		request.Response.WriteStatus(http.StatusForbidden)
		return nil, nil
	}
	result, _, err := sourcingconsole.Execute(ctx, g.DB(), console.UIPrincipal(ctx), action, request.GetBody(), nil)
	response := &v1.Response{}
	if err == nil {
		response.Data = result
		response.SetSuccess("操作成功")
		return response, nil
	}
	response.Code = 1005
	message := "客户开发操作失败，请稍后重试"
	var invalid *sourcing.ValidationError
	switch {
	case errors.Is(err, authz.ErrActionDenied):
		request.Response.WriteStatus(http.StatusForbidden)
		return nil, nil
	case errors.Is(err, sourcing.ErrDisabled), errors.Is(err, sourcingsearch.ErrDisabled), errors.Is(err, sourcingai.ErrDisabled):
		request.Response.WriteStatus(http.StatusNotFound)
		return nil, nil
	case errors.Is(err, sourcing.ErrConflict), errors.Is(err, sourcingsearch.ErrConflict), errors.Is(err, sourcingai.ErrConflict), errors.Is(err, bulkmail.ErrReviewConflict):
		response.Code = 1006
		message = "数据版本或操作编号冲突，请刷新后重试"
	case errors.Is(err, sourcing.ErrNotFound), errors.Is(err, sourcingsearch.ErrNotFound), errors.Is(err, sourcingai.ErrNotFound), errors.Is(err, bulkmail.ErrReviewNotFound):
		response.Code = 1003
		message = "记录不存在，请刷新列表"
	case errors.Is(err, sourcingsearch.ErrNotConfigured):
		response.Code = 1007
		message = "外部搜索未配置，请先完成搜索服务设置"
	case errors.Is(err, sourcingai.ErrNotConfigured):
		response.Code = 1007
		message = "AI 研究未配置，请核对模型、网页来源和研究开关"
	case errors.Is(err, sourcingai.ErrBudget), errors.Is(err, sourcingai.ErrUsage):
		response.Code = 1008
		message = "已达到研究限额，或模型用量未能确认，请核对任务预算"
	case errors.Is(err, sourcingsearch.ErrStorageRightsRequired):
		response.Code = 1007
		message = "尚未确认搜索结果存储权利，暂不能创建外部发现任务"
	case errors.Is(err, sourcing.ErrApproval):
		response.Code = 1003
		message = "尚不符合入库条件：请核对身份、邮箱来源及验证、禁止联系名单和策略版本"
	case errors.Is(err, bulkmail.ErrTooManyRecipients):
		response.Code = 1003
		message = "所选公司关联的邮件地址较多，请减少选择后预检（单次最多 50 条）"
	case errors.Is(err, bulkmail.ErrManualAddresses):
		response.Code = 1003
		message = "请填写有效邮箱地址，用换行、逗号或分号分隔"
	case errors.Is(err, bulkmail.ErrManualAddressLimit):
		response.Code = 1003
		message = "手动输入单次最多 50 条邮箱地址"
	case errors.Is(err, bulkmail.ErrConsentInvalid):
		response.Code = 1003
		message = "请核对邮箱、明确许可来源、证据编号和发生时间"
	case errors.Is(err, bulkmail.ErrConsentConflict):
		response.Code = 1006
		message = "已有更新或时间相同但不同的许可记录，请先查阅"
	case errors.Is(err, bulkmail.ErrConsentSuppressed):
		response.Code = 1003
		message = "该邮箱在禁止联系名单中，仍无法登记新的订阅许可"
	case errors.Is(err, bulkmail.ErrCampaignEmpty):
		response.Code = 1003
		message = "这份审核名单没有合格收件人，请处理待核实资料后重新预检"
	case errors.Is(err, bulkmail.ErrCampaignBudget):
		response.Code = 1008
		message = "客户群发额度不足，请检查已排队任务及当日用量"
	case errors.Is(err, bulkmail.ErrCampaignTemplate):
		response.Code = 1003
		message = "群发模板需要已经保存的静态 HTML，请将姓名等动态变量改为通用文案后重试"
	case mailprovider.IsLimit(err):
		response.Code = 1008
		message = err.Error()
	case errors.Is(err, bulkmail.ErrCampaignChanged), errors.Is(err, bulkmail.ErrAlreadyQueued):
		response.Code = 1006
		message = "模板、发件人、收件人许可或发送记录有变化，请重新核对名单和发送内容"
	case errors.Is(err, bulkmail.ErrCampaignPolicy), errors.Is(err, bulkmail.ErrConsentUnavailable):
		response.Code = 1007
		message = "邮件发送或订阅许可暂不可用，请核对 HTTPS 发件人和邮件设置"
	case errors.As(err, &invalid), errors.Is(err, strictjson.ErrInvalid), errors.Is(err, sourcingai.ErrInvalid):
		response.Code = 1003
		message = "请求参数或导入行无效，请检查字段、映射及数量限制"
	}
	response.SetError(errors.New(message))
	return response, nil
}

func (c *ControllerV1) StrategiesList(ctx context.Context, req *v1.StrategiesListReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingStrategiesList)
}
func (c *ControllerV1) StrategiesGet(ctx context.Context, req *v1.StrategiesGetReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingStrategiesGet)
}
func (c *ControllerV1) StrategiesCreate(ctx context.Context, req *v1.StrategiesCreateReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingStrategiesCreate)
}
func (c *ControllerV1) StrategiesUpdate(ctx context.Context, req *v1.StrategiesUpdateReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingStrategiesUpdate)
}
func (c *ControllerV1) CompaniesList(ctx context.Context, req *v1.CompaniesListReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingCompaniesList)
}
func (c *ControllerV1) CompaniesGet(ctx context.Context, req *v1.CompaniesGetReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingCompaniesGet)
}
func (c *ControllerV1) CompaniesCreate(ctx context.Context, req *v1.CompaniesCreateReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingCompaniesCreate)
}
func (c *ControllerV1) CompaniesUpdate(ctx context.Context, req *v1.CompaniesUpdateReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingCompaniesUpdate)
}
func (c *ControllerV1) CompaniesExclude(ctx context.Context, req *v1.CompaniesExcludeReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingCompaniesExclude)
}
func (c *ControllerV1) EvidenceAdd(ctx context.Context, req *v1.EvidenceAddReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingEvidenceAdd)
}
func (c *ControllerV1) ContactsAdd(ctx context.Context, req *v1.ContactsAddReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingContactsAdd)
}
func (c *ControllerV1) ImportPreview(ctx context.Context, req *v1.ImportPreviewReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingImportPreview)
}
func (c *ControllerV1) ImportCommit(ctx context.Context, req *v1.ImportCommitReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingImportCommit)
}
func (c *ControllerV1) CompaniesApprove(ctx context.Context, req *v1.CompaniesApproveReq) (*v1.Response, error) {
	return invoke(ctx, authz.SourcingCompaniesApprove)
}
