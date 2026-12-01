package email_template

import (
	v1 "billionmail-core/api/email_template/v1"
	"context"
	"testing"
)

func TestLanguageRoutesDisabledWithoutOwnerRBACDoNotUseDatabaseOrAI(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_BM4_ENABLED", "false")
	c := &ControllerV1{}
	ctx := context.Background()
	versions, err := c.LanguageVersions(ctx, &v1.LanguageVersionsReq{ID: 1})
	if err != nil || versions.Success {
		t.Fatal(versions, err)
	}
	models, err := c.TranslationModels(ctx, &v1.TranslationModelsReq{})
	if err != nil || models.Success {
		t.Fatal(models, err)
	}
	job, err := c.TranslationStatus(ctx, &v1.TranslationStatusReq{Key: "synthetic-translation"})
	if err != nil || job.Success {
		t.Fatal(job, err)
	}
	translation, err := c.TranslateLanguage(ctx, &v1.TranslateLanguageReq{TemplateID: 1})
	if err != nil || translation.Success {
		t.Fatal(translation, err)
	}
}
