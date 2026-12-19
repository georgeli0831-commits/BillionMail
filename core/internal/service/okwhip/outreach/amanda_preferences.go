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

	"github.com/gogf/gf/v2/database/gdb"
)

var (
	ErrPreferenceInput       = errors.New("请核对回复模式、模板、AI 要求及本次保存确认。模板名称不可重复")
	ErrPreferenceChanged     = errors.New("回复设置已被修改，请刷新后重新确认")
	ErrPreferenceUnavailable = errors.New("自动回复需要自动同步，AI 回复当前未开放，请检查配置或选择人工审核")
)

type AmandaPreset struct {
	Name string `json:"name"`
	Body string `json:"body"`
}

type AmandaPreferenceInput struct {
	Action      string         `json:"action"`
	Version     int64          `json:"version"`
	Mode        string         `json:"mode"`
	Presets     []AmandaPreset `json:"presets"`
	Selected    int            `json:"selected"`
	Instruction string         `json:"instruction"`
	Confirmed   bool           `json:"confirmed"`
}

type AmandaPreferenceData struct {
	Version     int64          `json:"version"`
	Mode        string         `json:"mode"`
	Presets     []AmandaPreset `json:"presets"`
	Selected    int            `json:"selected"`
	Instruction string         `json:"instruction"`
	Since       int64          `json:"-"`
	ThroughID   int64          `json:"-"`
}

func (p *AmandaPreferenceData) normalize() bool {
	if p.Mode != "manual" && p.Mode != "preset" && p.Mode != "ai" {
		return false
	}
	if len(p.Presets) > 10 || p.Mode == "preset" && len(p.Presets) == 0 {
		return false
	}
	if p.Selected < 0 || p.Selected >= max(1, len(p.Presets)) || !validText(p.Instruction, 0, 1000, true) {
		return false
	}
	p.Instruction = strings.TrimSpace(strings.ReplaceAll(p.Instruction, "\r\n", "\n"))
	for i := range p.Presets {
		item := &p.Presets[i]
		if !validText(item.Name, 1, 30, false) || !validText(item.Body, 1, 2000, true) {
			return false
		}
		item.Name = strings.TrimSpace(item.Name)
		item.Body = strings.TrimSpace(strings.ReplaceAll(item.Body, "\r\n", "\n"))
		for _, previous := range p.Presets[:i] {
			if strings.EqualFold(item.Name, previous.Name) {
				return false
			}
		}
	}
	return true
}

// Bind every effective boundary to the ciphertext, with a domain distinct
// from both message histories and generated drafts that share the cipher.
func (p AmandaPreferenceData) associatedData(actor int64) []byte {
	return []byte(fmt.Sprintf("okwhip:amanda:preferences:v1:%d:%d:%d:%d", actor, p.Version, p.Since, p.ThroughID))
}

func (p AmandaPreferenceData) seal(actor int64) (string, error) {
	box, err := messageCipher()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, box.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	defer clear(raw)
	return base64.RawStdEncoding.EncodeToString(box.Seal(nonce, nonce, raw, p.associatedData(actor))), nil
}

func (p *AmandaPreferenceData) open(actor int64, content string) error {
	box, err := messageCipher()
	if err != nil {
		return err
	}
	data, err := base64.RawStdEncoding.Strict().DecodeString(content)
	if err != nil || len(data) < box.NonceSize()+box.Overhead() {
		return ErrUnavailable
	}
	raw, err := box.Open(nil, data[:box.NonceSize()], data[box.NonceSize():], p.associatedData(actor))
	if err != nil {
		return ErrUnavailable
	}
	defer clear(raw)
	decoded := AmandaPreferenceData{Since: p.Since, ThroughID: p.ThroughID}
	if json.Unmarshal(raw, &decoded) != nil || decoded.Version != p.Version || !decoded.normalize() {
		return ErrUnavailable
	}
	*p = decoded
	return nil
}

func loadAmandaPreferences(ctx context.Context, tx gdb.TX, actor int64) (AmandaPreferenceData, error) {
	row, err := tx.Ctx(ctx).GetOne("SELECT version,since,through_id,content FROM okwhip_amanda_preferences WHERE actor=?", actor)
	if err != nil {
		return AmandaPreferenceData{}, err
	}
	if row.IsEmpty() {
		return AmandaPreferenceData{Mode: "manual", Presets: []AmandaPreset{}}, nil
	}
	out := AmandaPreferenceData{Version: row["version"].Int64(), Since: row["since"].Int64(), ThroughID: row["through_id"].Int64()}
	if err := out.open(actor, row["content"].String()); err != nil {
		return AmandaPreferenceData{}, err
	}
	return out, nil
}

func AmandaPreferences(ctx context.Context, db gdb.DB, actor int64, in AmandaPreferenceInput) (AmandaPreferenceData, error) {
	var out AmandaPreferenceData
	switch in.Action {
	case "get":
		if in.Confirmed || in.Version != 0 || in.Mode != "" || len(in.Presets) != 0 || in.Selected != 0 || in.Instruction != "" {
			return AmandaPreferenceData{}, ErrPreferenceInput
		}
	case "save":
		if !in.Confirmed || in.Version < 0 || in.Version == math.MaxInt64 || len(in.Presets) > 10 {
			return AmandaPreferenceData{}, ErrPreferenceInput
		}
		out = AmandaPreferenceData{Version: in.Version + 1, Mode: in.Mode, Presets: append([]AmandaPreset{}, in.Presets...), Selected: in.Selected, Instruction: in.Instruction}
		if !out.normalize() {
			return AmandaPreferenceData{}, ErrPreferenceInput
		}
	default:
		return AmandaPreferenceData{}, ErrPreferenceInput
	}
	err := liveAmanda().transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit {
			return ErrPaused
		}
		if in.Action == "get" {
			var err error
			out, err = loadAmandaPreferences(ctx, tx, actor)
			return err
		}
		if out.Mode != "manual" && (!amandaSyncEnabled() || out.Mode == "ai" && !amandaAIEnabled()) {
			return ErrPreferenceUnavailable
		}
		// Setting changes and incoming inserts are serialized by lockDelivery.
		// The worker must check both boundaries, including for late imports.
		row, err := tx.Ctx(ctx).GetOne("SELECT coalesce(max(id),0) AS latest FROM okwhip_amanda_messages WHERE actor=?", actor)
		if err != nil {
			return err
		}
		out.Since, out.ThroughID = a.now.Unix(), row["latest"].Int64()
		content, err := out.seal(actor)
		if err != nil {
			return err
		}
		if in.Version == 0 {
			row, err = tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_amanda_preferences(actor,version,since,through_id,content)
 VALUES(?,?,?,?,?) ON CONFLICT(actor) DO NOTHING RETURNING version`, actor, out.Version, out.Since, out.ThroughID, content)
		} else {
			row, err = tx.Ctx(ctx).GetOne(`UPDATE okwhip_amanda_preferences SET version=?,since=?,through_id=?,content=?
 WHERE actor=? AND version=? RETURNING version`, out.Version, out.Since, out.ThroughID, content, actor, in.Version)
		}
		if err != nil {
			return err
		}
		if row.IsEmpty() {
			return ErrPreferenceChanged
		}
		return nil
	})
	if err != nil {
		return AmandaPreferenceData{}, safe(err)
	}
	return out, nil
}
