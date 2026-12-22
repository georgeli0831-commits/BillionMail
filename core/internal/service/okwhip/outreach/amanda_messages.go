package outreach

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"os"
	"regexp"

	"strings"

	"billionmail-core/internal/service/okwhip/outreachsmtp"
	"github.com/gogf/gf/v2/database/gdb"
)

var threadRef = regexp.MustCompile("^ws-[0-9a-f]{32}$")

type letter struct{ Subject, Body, MessageID string }

// Keep the body, subject and incoming provider identifier out of the delivery
// evidence and SQL logs. Bind ciphertext to the owner and immutable references.
func messageCipher() (cipher.AEAD, error) {
	root, err := base64.StdEncoding.Strict().DecodeString(os.Getenv(outreachsmtp.KeyEnv))
	defer clear(root)
	if err != nil || len(root) != 32 || !outreachsmtp.KeyReady() {
		return nil, ErrUnavailable
	}
	mac := hmac.New(sha256.New, root)
	mac.Write([]byte("okwhip:amanda:conversation:v1"))
	key := mac.Sum(nil)
	defer clear(key)
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

type messageKey struct {
	Actor                         int64
	Thread, Ref, Direction, Event string
	Stamp                         int64
}

func (k messageKey) associatedData() []byte { b, _ := json.Marshal(k); return b }

func (k messageKey) insert(ctx context.Context, tx gdb.TX, l letter) (bool, error) {
	sealed, err := k.seal(l)
	if err != nil {
		return false, err
	}
	row, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_amanda_messages(actor,thread_ref,delivery_ref,direction,event_key,stamp,content)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(actor,event_key) DO NOTHING RETURNING id`, k.Actor, k.Thread, k.Ref, k.Direction, k.Event, k.Stamp, sealed)
	return !row.IsEmpty(), err
}

func (k messageKey) seal(l letter) (string, error) {
	box, err := messageCipher()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, box.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return "", err
	}
	raw, err := json.Marshal(l)
	if err != nil {
		return "", err
	}
	defer clear(raw)
	return base64.RawStdEncoding.EncodeToString(box.Seal(nonce, nonce, raw, k.associatedData())), nil
}

func readLetter(row gdb.Record) (letter, error) {
	k := messageKey{row["actor"].Int64(), row["thread_ref"].String(), row["delivery_ref"].String(), row["direction"].String(), row["event_key"].String(), row["stamp"].Int64()}
	return k.open(row["content"].String())
}
func (k messageKey) open(content string) (letter, error) {
	var out letter
	box, err := messageCipher()
	if err != nil {
		return out, err
	}
	data, err := base64.RawStdEncoding.DecodeString(content)
	if err != nil || len(data) < box.NonceSize()+box.Overhead() {
		return out, ErrUnavailable
	}
	raw, err := box.Open(nil, data[:box.NonceSize()], data[box.NonceSize():], k.associatedData())
	if err != nil {
		return out, ErrUnavailable
	}
	defer clear(raw)
	if json.Unmarshal(raw, &out) != nil {
		return letter{}, ErrUnavailable
	}
	return out, nil
}

func recordOutbound(ctx context.Context, tx gdb.TX, actor int64, root string, msg outreachsmtp.Message, stamp int64) error {
	ok, err := (messageKey{actor, root, msg.Reference, "out", "out:" + msg.Reference, stamp}).insert(ctx, tx, letter{Subject: msg.Subject, Body: msg.PlainBody()})
	if err != nil || !ok {
		return ErrUnavailable
	}
	return nil
}

type AmandaThreadsInput struct {
	Sync    bool   `json:"sync"`
	View    string `json:"view"`
	Page    int    `json:"page"`
	Query   string `json:"query"`
	GroupID int64  `json:"group_id"`
	History string `json:"history"`
	Before  string `json:"before"`
}
type AmandaThreads struct {
	Total      int            `json:"total"`
	Today      string         `json:"today"`
	Threads    []AmandaThread `json:"threads"`
	DailyLimit int            `json:"daily_limit"`
	Remaining  int            `json:"remaining"`
	Scanned    int            `json:"scanned"`
	Synced     int            `json:"synced"`
}
type AmandaThread struct {
	BounceReason string          `json:"bounce_reason,omitempty"`
	ID           string          `json:"id"`
	Recipient    string          `json:"recipient"`
	Subject      string          `json:"subject"`
	UpdatedAt    int64           `json:"updated_at"`
	CanReply     bool            `json:"can_reply"`
	BlockReason  string          `json:"block_reason"`
	Unread       int             `json:"unread"`
	Draft        string          `json:"draft,omitempty"`
	DraftState   string          `json:"draft_state,omitempty"`
	Company      string          `json:"company,omitempty"`
	Eligible     bool            `json:"can_plan,omitempty"`
	HasMore      bool            `json:"has_more,omitempty"`
	Before       string          `json:"before,omitempty"`
	Followup     *AmandaPlan     `json:"followup,omitempty"`
	Feedback     string          `json:"feedback,omitempty"`
	FeedbackAt   int64           `json:"feedback_at,omitempty"`
	Messages     []AmandaMessage `json:"messages"`
}
type AmandaMessage struct {
	ID        string `json:"id"`
	Direction string `json:"direction"`
	Body      string `json:"body"`
	At        int64  `json:"at"`
	State     string `json:"state"`
}

func AmandaConversations(ctx context.Context, db gdb.DB, actor int64, in AmandaThreadsInput) (AmandaThreads, error) {
	return liveAmanda().conversations(ctx, db, actor, in, readAmandaMailbox)
}

// A background scan never loads message histories or checks send eligibility
// for every correspondent. Only the foreground thread view needs those.
func syncAmandaInbox(ctx context.Context, db gdb.DB, actor int64) error {
	_, err := liveAmanda().syncInbox(ctx, db, actor, readAmandaMailbox)
	return err
}

func (s amandaService) conversations(ctx context.Context, db gdb.DB, actor int64, in AmandaThreadsInput, read inboxRead) (AmandaThreads, error) {
	var out AmandaThreads
	if !in.valid() {
		return out, ErrSelection
	}
	if in.Sync {
		var err error
		if out, err = s.syncInbox(ctx, db, actor, read); err != nil {
			return AmandaThreads{}, err
		}
	}
	out.Threads = []AmandaThread{}
	err := s.transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit {
			return ErrPaused
		}
		out.DailyLimit, out.Remaining = a.status.DailyLimit, a.status.Remaining
		return a.loadConversations(ctx, tx, &out, in)
	})
	if err != nil {
		return AmandaThreads{}, safe(err)
	}
	return out, nil
}

func inboundEvent(email, messageID string) string {
	event := sha256.Sum256([]byte(email + "\x00" + messageID))
	return "in:" + hex.EncodeToString(event[:])
}

func (a amandaSnapshot) linkReply(ctx context.Context, tx gdb.TX, v outreachsmtp.AmandaInbound, allowPreset bool) (bool, error) {
	if !threadRef.MatchString(v.Reference) || !outreachsmtp.ValidAmandaMessageID(v.MessageID) || !outreachsmtp.ValidAmandaRecipient(v.Sender) || len(v.Body) > 32000 || len(v.Subject) > 1024 {
		return false, nil
	}
	email := strings.ToLower(v.Sender)
	row, err := tx.Ctx(ctx).GetOne(`SELECT COALESCE(evidence->>'thread_ref',reference) AS root FROM okwhip_outreach_deliveries
 WHERE actor=? AND mailbox=? AND email=? AND reference=? AND state='accepted' FOR SHARE`, a.actor, a.status.Sender, email, v.Reference)
	if err != nil || row.IsEmpty() {
		return false, err
	}
	root := row["root"].String()
	if !threadRef.MatchString(root) {
		return false, ErrUnavailable
	}
	stamp := v.ReceivedAt
	if stamp < 1 || stamp > a.now.Unix() {
		stamp = a.now.Unix()
	}
	key := messageKey{a.actor, root, v.Reference, "in", inboundEvent(email, v.MessageID), stamp}
	inserted, err := key.insert(ctx, tx, letter{Subject: v.Subject, Body: v.Body, MessageID: v.MessageID})
	if err != nil {
		return false, err
	}
	if !inserted {
		// The sender controls Message-ID. Never trust a replay's new text.
		stored, err := tx.Ctx(ctx).GetOne(storedAmandaInbound+
			" AND m.event_key=? AND m.thread_ref=? AND m.delivery_ref=? AND d.email=?",
			a.actor, a.status.Sender, key.Event, root, v.Reference, email)
		if err != nil || stored.IsEmpty() {
			return false, err
		}
		return false, a.reviewStoredOptOut(ctx, tx, stored)
	}
	_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor)
 VALUES('outreach',?,'reply',?,?,?) ON CONFLICT(line,reference,kind) DO NOTHING`, v.Reference, a.status.Sender, a.now.Unix(), a.actor)
	if err == nil {
		switch {
		case explicitOptOut(letter{Body: v.Body, Subject: v.Subject}):
			err = a.inboxFeedback(ctx, tx, v.Reference, email, "unsubscribe")
		case allowPreset:
			err = a.queuePreset(ctx, tx, key, v)
		}
	}
	return true, err
}

func replySubject(v string) string {
	v = strings.Join(strings.Fields(v), " ")
	if !validText(v, 1, 160, false) {
		v = "OK Whip"
	}
	if !strings.HasPrefix(strings.ToLower(v), "re:") {
		v = "Re: " + v
	}
	if len([]rune(v)) > 160 {
		v = string([]rune(v)[:160])
	}
	return strings.TrimSpace(v)
}
