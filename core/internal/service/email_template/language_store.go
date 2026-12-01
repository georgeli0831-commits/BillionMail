package email_template

import (
	"context"
	"errors"
	"time"

	"github.com/gogf/gf/v2/database/gdb"
	"github.com/gogf/gf/v2/frame/g"
)

// Additive tables intentionally do not change legacy email_templates columns.
// Jobs reserve an attempt before external I/O; only validated output creates a
// template and its language relation in the same transaction.
func initializeLanguages(ctx context.Context, db gdb.DB) error {
	for _, statement := range []string{
		`CREATE TABLE IF NOT EXISTS okwhip_email_language_versions(template_id INTEGER PRIMARY KEY,root_id INTEGER NOT NULL,parent_id INTEGER NOT NULL,locale VARCHAR(20) NOT NULL,created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL)`,
		`CREATE INDEX IF NOT EXISTS okwhip_email_language_root ON okwhip_email_language_versions(root_id,created_at)`,
		`CREATE TABLE IF NOT EXISTS okwhip_email_translation_jobs(key VARCHAR(80) PRIMARY KEY,fingerprint VARCHAR(64) NOT NULL,state VARCHAR(20) NOT NULL,template_id INTEGER NOT NULL,target_language VARCHAR(20) NOT NULL,result_template_id INTEGER NOT NULL DEFAULT 0,error_code VARCHAR(60) NOT NULL DEFAULT '',created_at BIGINT NOT NULL,updated_at BIGINT NOT NULL)`,
	} {
		if _, err := db.Exec(ctx, statement); err != nil {
			return err
		}
	}
	return nil
}

func readTranslationJob(ctx context.Context, db gdb.DB, key string) (*TranslationJob, error) {
	row, err := db.GetOne(ctx, `SELECT * FROM okwhip_email_translation_jobs WHERE key=?`, key)
	if err != nil {
		return nil, err
	}
	if row.IsEmpty() {
		return nil, nil
	}
	category, reason := translationFailureFields(row["error_code"].String())
	return &TranslationJob{Key: row["key"].String(), Fingerprint: row["fingerprint"].String(), State: row["state"].String(), TemplateID: row["template_id"].Int(), TargetLanguage: row["target_language"].String(), ResultTemplateID: row["result_template_id"].Int(), ErrorCode: category, ValidationReason: reason, CreatedAt: row["created_at"].Int64(), UpdatedAt: row["updated_at"].Int64()}, nil
}

func TranslationStatus(ctx context.Context, key string) (*TranslationJob, error) {
	if !languageKey.MatchString(key) {
		return nil, ErrLanguageRequest
	}
	db := g.DB()
	if err := initializeLanguages(ctx, db); err != nil {
		return nil, err
	}
	job, err := readTranslationJob(ctx, db, key)
	if err != nil {
		return nil, err
	}
	if job == nil {
		return nil, errors.New("找不到翻译任务")
	}
	return job, nil
}

func LanguageVersions(ctx context.Context, id int) ([]LanguageVersion, error) {
	return languageVersions(ctx, g.DB(), id)
}

func languageVersions(ctx context.Context, db gdb.DB, id int) ([]LanguageVersion, error) {
	if id <= 0 {
		return nil, ErrLanguageRequest
	}
	if err := initializeLanguages(ctx, db); err != nil {
		return nil, err
	}
	var template *struct {
		ID int `orm:"id"`
	}
	err := db.Model("email_templates").Ctx(ctx).Where("id", id).Scan(&template)
	if err != nil {
		return nil, err
	}
	if template == nil {
		return nil, errors.New("找不到邮件模板")
	}
	root := id
	row, err := db.GetOne(ctx, `SELECT root_id FROM okwhip_email_language_versions WHERE template_id=?`, id)
	if err != nil {
		return nil, err
	}
	if !row.IsEmpty() {
		root = row["root_id"].Int()
	}
	var original *struct {
		TempName   string `orm:"temp_name"`
		CreateTime int64  `orm:"create_time"`
	}
	err = db.Model("email_templates").Ctx(ctx).Where("id", root).Scan(&original)
	if err != nil {
		return nil, err
	}
	if original == nil {
		return nil, errors.New("原始模板已删除，无法读取语言关系")
	}
	versions := []LanguageVersion{{TemplateID: root, RootID: root, ParentID: 0, Locale: "source", Name: original.TempName, CreatedAt: int64(original.CreateTime)}}
	rows, err := db.GetAll(ctx, `SELECT v.*,t.temp_name FROM okwhip_email_language_versions v JOIN email_templates t ON t.id=v.template_id WHERE v.root_id=? ORDER BY v.created_at,v.template_id`, root)
	if err != nil {
		return nil, err
	}
	for _, item := range rows {
		versions = append(versions, LanguageVersion{TemplateID: item["template_id"].Int(), RootID: root, ParentID: item["parent_id"].Int(), Locale: item["locale"].String(), Name: item["temp_name"].String(), CreatedAt: item["created_at"].Int64()})
	}
	return versions, nil
}

func reserveTranslation(ctx context.Context, db gdb.DB, input TranslateTemplateInput, fingerprint string) (*TranslationJob, bool, error) {
	now := time.Now().Unix()
	result, err := db.Exec(ctx, `INSERT INTO okwhip_email_translation_jobs(key,fingerprint,state,template_id,target_language,created_at,updated_at) VALUES(?,?,'started',?,?,?,?) ON CONFLICT(key) DO NOTHING`, input.IdempotencyKey, fingerprint, input.TemplateID, input.TargetLanguage, now, now)
	if err != nil {
		return nil, false, err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return nil, false, err
	}
	job, err := readTranslationJob(ctx, db, input.IdempotencyKey)
	if err != nil {
		return nil, false, err
	}
	if job == nil {
		return nil, false, ErrLanguagePending
	}
	if job.Fingerprint != fingerprint {
		return nil, false, ErrLanguageConflict
	}
	return job, count == 1, nil
}
