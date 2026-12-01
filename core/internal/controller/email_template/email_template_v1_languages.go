package email_template

import (
	v1 "billionmail-core/api/email_template/v1"
	"billionmail-core/internal/service/askai"
	"billionmail-core/internal/service/email_template"
	"billionmail-core/internal/service/okwhip/authz"
	"context"
	"errors"
)

func (c *ControllerV1) LanguageVersions(ctx context.Context, req *v1.LanguageVersionsReq) (res *v1.LanguageVersionsRes, err error) {
	res = &v1.LanguageVersionsRes{}
	if !authz.Enabled() {
		res.SetError(errors.New("请先启用后台权限校验"))
		return res, nil
	}
	res.Data, err = email_template.LanguageVersions(ctx, req.ID)
	if err != nil {
		res.SetError(err)
		return res, nil
	}
	res.SetSuccess("已读取语言版本")
	return res, nil
}
func (c *ControllerV1) TranslateLanguage(ctx context.Context, req *v1.TranslateLanguageReq) (res *v1.TranslateLanguageRes, err error) {
	res = &v1.TranslateLanguageRes{}
	if !authz.Enabled() {
		res.SetError(errors.New("请先启用后台权限校验"))
		return res, nil
	}
	translate := c.translateLanguage
	if translate == nil {
		translate = email_template.TranslateLanguage
	}
	res.Data, err = translate(ctx, email_template.TranslateTemplateInput{TemplateID: req.TemplateID, SourceLanguage: req.SourceLanguage, TargetLanguage: req.TargetLanguage, Supplier: req.Supplier, Model: req.Model, IdempotencyKey: req.IdempotencyKey})
	if err != nil {
		res.SetError(err)
		return res, nil
	}
	res.SetSuccess("翻译任务状态已更新")
	return res, nil
}
func (c *ControllerV1) TranslationStatus(ctx context.Context, req *v1.TranslationStatusReq) (res *v1.TranslationStatusRes, err error) {
	res = &v1.TranslationStatusRes{}
	if !authz.Enabled() {
		res.SetError(errors.New("请先启用后台权限校验"))
		return res, nil
	}
	res.Data, err = email_template.TranslationStatus(ctx, req.Key)
	if err != nil {
		res.SetError(err)
		return res, nil
	}
	res.SetSuccess("已读取翻译任务")
	return res, nil
}
func (c *ControllerV1) TranslationModels(ctx context.Context, req *v1.TranslationModelsReq) (res *v1.TranslationModelsRes, err error) {
	res = &v1.TranslationModelsRes{}
	if !authz.Enabled() {
		res.SetError(errors.New("请先启用后台权限校验"))
		return res, nil
	}
	res.Data, err = askai.DraftModelChoices()
	if err != nil {
		res.SetError(err)
		return res, nil
	}
	res.SetSuccess("已读取已保存模型")
	return res, nil
}
