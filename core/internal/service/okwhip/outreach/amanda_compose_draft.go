package outreach

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

var (
	ErrComposeDraftInput   = errors.New("请核对草稿的渠道、版本、模板及内容长度")
	ErrComposeDraftChanged = errors.New("草稿已在其他页面更新，请先保留当前内容，再刷新读取最新草稿")
)

// Design blocks use the same strict nested contract as a batch. The owner is taken from
// the session. Recipients, send authorizations and review state never persist.
type AmandaComposeDraftInput struct {
	Design      *outreachsmtp.Design `json:"design,omitempty"`
	Action      string               `json:"action"`
	Channel     string               `json:"channel"`
	Version     *int64               `json:"version,omitempty"`
	Subject     string               `json:"subject"`
	Body        string               `json:"body"`
	BodyMode    string               `json:"body_mode"`
	TemplateID  int64                `json:"template_id"`
	Name        string               `json:"name"`
	IncludeLogo bool                 `json:"include_logo"`
}

type AmandaComposeDraftData struct {
	Design      *outreachsmtp.Design `json:"design,omitempty"`
	Channel     string               `json:"channel"`
	Version     int64                `json:"version"`
	Subject     string               `json:"subject"`
	Body        string               `json:"body"`
	BodyMode    string               `json:"body_mode"`
	TemplateID  int64                `json:"template_id"`
	Name        string               `json:"name"`
	IncludeLogo bool                 `json:"include_logo"`
	UpdatedAt   int64                `json:"updated_at"`
}

// Preserve the exact editable text, including HTML indentation and newlines.
// Drafts can be incomplete. Actual dispatch still applies its own validation.
func (d AmandaComposeDraftData) valid() bool {
	var subjectLimit, bodyLimit int
	switch d.Channel {
	case "single":
		if d.Design != nil || d.BodyMode != "plain" && d.BodyMode != "html" && d.BodyMode != "template" ||
			d.TemplateID < 0 || !validText(d.Name, 0, 80, false) {
			return false
		}
		subjectLimit, bodyLimit = 200, 150000
	case "amanda":
		if !d.Design.Valid() || d.BodyMode != "plain" || d.TemplateID != 0 || d.Name != "" || d.IncludeLogo {
			return false
		}
		subjectLimit, bodyLimit = 160, 32000
	default:
		return false
	}
	if !validText(d.Subject, 0, subjectLimit, false) || !utf8.ValidString(d.Body) || utf8.RuneCountInString(d.Body) > bodyLimit {
		return false
	}
	for _, ch := range strings.ReplaceAll(d.Body, "\r\n", "\n") {
		if ch != '\n' && ch != '\t' && unicode.IsControl(ch) {
			return false
		}
	}
	return true
}

func (d AmandaComposeDraftData) associatedData(actor int64) []byte {
	return []byte(fmt.Sprintf("okwhip:amanda:compose:v1:%d:%s:%d:%d", actor, d.Channel, d.Version, d.UpdatedAt))
}

func (d AmandaComposeDraftData) seal(actor int64) (string, error) {
	return sealAmandaDraft(d, d.associatedData(actor))
}

func sealAmandaDraft(d any, associated []byte) (string, error) {
	box, err := messageCipher()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, box.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	defer clear(raw)
	return base64.RawStdEncoding.EncodeToString(box.Seal(nonce, nonce, raw, associated)), nil
}

func openAmandaDraft(content string, associated []byte, dst any) error {
	box, err := messageCipher()
	if err != nil {
		return err
	}
	sealed, err := base64.RawStdEncoding.Strict().DecodeString(content)
	if err != nil || len(sealed) < box.NonceSize()+box.Overhead() {
		return ErrUnavailable
	}
	raw, err := box.Open(nil, sealed[:box.NonceSize()], sealed[box.NonceSize():], associated)
	if err != nil {
		return ErrUnavailable
	}
	defer clear(raw)
	if json.Unmarshal(raw, dst) != nil {
		return ErrUnavailable
	}
	return nil
}

func (d *AmandaComposeDraftData) open(actor int64, content string) error {
	var decoded AmandaComposeDraftData
	if openAmandaDraft(content, d.associatedData(actor), &decoded) != nil || decoded.Channel != d.Channel || decoded.Version != d.Version ||
		decoded.UpdatedAt != d.UpdatedAt || !decoded.valid() {
		return ErrUnavailable
	}
	*d = decoded
	return nil
}

func AmandaComposeDraft(ctx context.Context, db gdb.DB, actor int64, in AmandaComposeDraftInput) (AmandaComposeDraftData, error) {
	out := AmandaComposeDraftData{Channel: in.Channel}
	switch in.Action {
	case "get":
		if in != (AmandaComposeDraftInput{Action: "get", Channel: in.Channel}) || in.Channel != "single" && in.Channel != "amanda" {
			return AmandaComposeDraftData{}, ErrComposeDraftInput
		}
		out.BodyMode = "plain"
		if in.Channel == "single" {
			out.BodyMode = "template"
		}
	case "save":
		if in.Version == nil || *in.Version < 0 || *in.Version == math.MaxInt64 {
			return AmandaComposeDraftData{}, ErrComposeDraftInput
		}
		out = AmandaComposeDraftData{Design: in.Design, Channel: in.Channel, Version: *in.Version + 1, Subject: in.Subject,
			Body: in.Body, BodyMode: in.BodyMode, TemplateID: in.TemplateID, Name: in.Name, IncludeLogo: in.IncludeLogo}
		if !out.valid() {
			return AmandaComposeDraftData{}, ErrComposeDraftInput
		}
	default:
		return AmandaComposeDraftData{}, ErrComposeDraftInput
	}
	err := liveAmanda().transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit {
			return ErrPaused
		}
		if in.Action == "get" {
			row, err := tx.Ctx(ctx).GetOne("SELECT version,updated_at,content FROM okwhip_amanda_compose_drafts WHERE actor=? AND channel=?", actor, out.Channel)
			if err != nil || row.IsEmpty() {
				return err
			}
			out.Version, out.UpdatedAt = row["version"].Int64(), row["updated_at"].Int64()
			return out.open(actor, row["content"].String())
		}
		out.UpdatedAt = a.now.Unix()
		content, err := out.seal(actor)
		if err != nil {
			return err
		}
		// Compare and write in SQL. Even an empty draft keeps its revision so
		// that a stale browser cannot recreate content after a deliberate clear.
		var row gdb.Record
		if out.Version == 1 {
			row, err = tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_amanda_compose_drafts(actor,channel,version,updated_at,content)
 VALUES(?,?,?,?,?) ON CONFLICT(actor,channel) DO NOTHING RETURNING version`, actor, out.Channel, out.Version, out.UpdatedAt, content)
		} else {
			row, err = tx.Ctx(ctx).GetOne(`UPDATE okwhip_amanda_compose_drafts SET version=?,updated_at=?,content=?
 WHERE actor=? AND channel=? AND version=? RETURNING version`, out.Version, out.UpdatedAt, content, actor, out.Channel, out.Version-1)
		}
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrComposeDraftChanged
		}
		return nil
	})
	if err != nil {
		return AmandaComposeDraftData{}, safe(err)
	}
	return out, nil
}
