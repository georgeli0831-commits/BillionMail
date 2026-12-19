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
	"strconv"
	"strings"

	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/okwhip/bulkmail"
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
	box, err := messageCipher()
	if err != nil {
		return false, err
	}
	nonce := make([]byte, box.NonceSize())
	if _, err = rand.Read(nonce); err != nil {
		return false, err
	}
	raw, err := json.Marshal(l)
	if err != nil {
		return false, err
	}
	defer clear(raw)
	sealed := base64.RawStdEncoding.EncodeToString(box.Seal(nonce, nonce, raw, k.associatedData()))
	row, err := tx.Ctx(ctx).GetOne(`INSERT INTO okwhip_amanda_messages(actor,thread_ref,delivery_ref,direction,event_key,stamp,content)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(actor,event_key) DO NOTHING RETURNING id`, k.Actor, k.Thread, k.Ref, k.Direction, k.Event, k.Stamp, sealed)
	return !row.IsEmpty(), err
}

func readLetter(row gdb.Record) (letter, error) {
	var out letter
	k := messageKey{row["actor"].Int64(), row["thread_ref"].String(), row["delivery_ref"].String(), row["direction"].String(), row["event_key"].String(), row["stamp"].Int64()}
	box, err := messageCipher()
	if err != nil {
		return out, err
	}
	data, err := base64.RawStdEncoding.DecodeString(row["content"].String())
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
	ok, err := (messageKey{actor, root, msg.Reference, "out", "out:" + msg.Reference, stamp}).insert(ctx, tx, letter{Subject: msg.Subject, Body: msg.Body})
	if err != nil || !ok {
		return ErrUnavailable
	}
	return nil
}

type AmandaThreadsInput struct {
	Sync bool `json:"sync"`
}
type AmandaThreads struct {
	Threads    []AmandaThread `json:"threads"`
	DailyLimit int            `json:"daily_limit"`
	Remaining  int            `json:"remaining"`
	Scanned    int            `json:"scanned"`
	Synced     int            `json:"synced"`
}
type AmandaThread struct {
	ID          string          `json:"id"`
	Recipient   string          `json:"recipient"`
	Subject     string          `json:"subject"`
	UpdatedAt   int64           `json:"updated_at"`
	CanReply    bool            `json:"can_reply"`
	BlockReason string          `json:"block_reason"`
	Unread      int             `json:"unread"`
	Draft       string          `json:"draft,omitempty"`
	DraftState  string          `json:"draft_state,omitempty"`
	Messages    []AmandaMessage `json:"messages"`
}
type AmandaMessage struct {
	ID        string `json:"id"`
	Direction string `json:"direction"`
	Body      string `json:"body"`
	At        int64  `json:"at"`
	State     string `json:"state"`
}

type inboxRead func(context.Context, string, func(string, string) bool) ([]outreachsmtp.AmandaInbound, int, error)

func readAmandaMailbox(ctx context.Context, credential string, match func(string, string) bool) ([]outreachsmtp.AmandaInbound, int, error) {
	return outreachsmtp.ReadAmandaReplies(ctx, brokerhttp.DialMailbox, credential, match)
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

func (s amandaService) syncInbox(ctx context.Context, db gdb.DB, actor int64, read inboxRead) (AmandaThreads, error) {
	var out AmandaThreads
	var credential string
	err := s.transaction(ctx, db, actor, AmandaLookup{}, func(_ context.Context, _ gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit {
			return ErrPaused
		}
		credential = a.box.credential
		return nil
	})
	if err != nil {
		return AmandaThreads{}, safe(err)
	}
	// Never hold the sending or opt-out locks while contacting IMAP.
	failed := false
	match := func(ref, sender string) bool {
		if failed || !threadRef.MatchString(ref) {
			return false
		}
		r, err := db.GetOne(ctx, "SELECT 1 FROM okwhip_outreach_deliveries WHERE actor=? AND mailbox=? AND reference=? AND email=? AND state='accepted'", actor, outreachsmtp.AmandaEmail, ref, strings.ToLower(sender))
		if err != nil {
			failed = true
			return false
		}
		return !r.IsEmpty()
	}
	inbound, scanned, readErr := read(ctx, credential, match)
	failed = failed || readErr != nil || scanned < 0 || scanned > 50 || len(inbound) > scanned
	err = s.transaction(ctx, db, actor, AmandaLookup{}, func(ctx context.Context, tx gdb.TX, a amandaSnapshot) error {
		if !a.status.CanSetLimit || credential != a.box.credential {
			return ErrPaused
		}
		if failed {
			// Commit the error flag, never a partial scan or the provider error text.
			_, err := tx.Ctx(ctx).Exec(`INSERT INTO okwhip_amanda_inbox(actor,sync_error) VALUES(?,true)
 ON CONFLICT(actor) DO UPDATE SET sync_error=true`, actor)
			return err
		}
		for _, v := range inbound {
			linked, err := a.linkReply(ctx, tx, v)
			if err != nil {
				return err
			}
			if linked {
				out.Synced++
			}
		}
		_, err := tx.Ctx(ctx).Exec(`INSERT INTO okwhip_amanda_inbox(actor,last_sync) VALUES(?,?)
 ON CONFLICT(actor) DO UPDATE SET last_sync=greatest(okwhip_amanda_inbox.last_sync,excluded.last_sync),sync_error=false`, actor, a.now.Unix())
		return err
	})
	if err != nil {
		return AmandaThreads{}, safe(err)
	}
	if failed {
		return AmandaThreads{}, ErrUnavailable
	}
	out.Scanned = scanned
	return out, nil
}

func (s amandaService) conversations(ctx context.Context, db gdb.DB, actor int64, in AmandaThreadsInput, read inboxRead) (AmandaThreads, error) {
	var out AmandaThreads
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
		return a.loadConversations(ctx, tx, &out)
	})
	if err != nil {
		return AmandaThreads{}, safe(err)
	}
	return out, nil
}

func (a amandaSnapshot) linkReply(ctx context.Context, tx gdb.TX, v outreachsmtp.AmandaInbound) (bool, error) {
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
	event := sha256.Sum256([]byte(email + "\x00" + v.MessageID))
	key := messageKey{a.actor, root, v.Reference, "in", "in:" + hex.EncodeToString(event[:]), stamp}
	inserted, err := key.insert(ctx, tx, letter{Subject: v.Subject, Body: v.Body, MessageID: v.MessageID})
	if err != nil || !inserted {
		return false, err
	}
	_, err = tx.Ctx(ctx).Exec(`INSERT INTO okwhip_mail_feedback(line,reference,kind,mailbox,stamp,actor)
 VALUES('outreach',?,'reply',?,?,?) ON CONFLICT(line,reference,kind) DO NOTHING`, v.Reference, a.status.Sender, a.now.Unix(), a.actor)
	if err == nil {
		err = a.queuePreset(ctx, tx, key, v)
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

func (a amandaSnapshot) loadConversations(ctx context.Context, tx gdb.TX, out *AmandaThreads) error {
	// Prioritize unread threads before pagination. Include the highest
	// inbound ID even if it arrived late with an older message timestamp.
	rows, err := tx.Ctx(ctx).GetAll(`WITH totals AS (
 SELECT m.thread_ref,max(m.stamp) AS latest,max(m.id) FILTER (WHERE m.direction='in') AS newest_in,
 `+amandaUnreadCount+` AS unread`+amandaInboxScope+`
 GROUP BY m.thread_ref HAVING bool_or(m.direction='in')),
 recent AS (SELECT * FROM totals ORDER BY (unread>0) DESC,latest DESC,thread_ref LIMIT 100)
 SELECT m.*,r.unread,coalesce(root.evidence->>'delivery_address',root.email) AS recipient
 FROM recent r JOIN okwhip_outreach_deliveries root ON root.reference=r.thread_ref
 JOIN LATERAL (SELECT x.*,d.state FROM okwhip_amanda_messages x
 JOIN okwhip_outreach_deliveries d ON d.reference=x.delivery_ref AND d.actor=root.actor AND d.mailbox=root.mailbox AND d.email=root.email
 WHERE x.thread_ref=r.thread_ref AND x.actor=root.actor AND (x.direction='out' OR d.state='accepted')
 ORDER BY (x.id=r.newest_in) DESC,x.stamp DESC,x.id DESC LIMIT 50) m ON true
 ORDER BY (r.unread>0) DESC,r.latest DESC,r.thread_ref,m.stamp,m.id`, a.actor, a.status.Sender)
	if err != nil {
		return err
	}
	var thread *AmandaThread
	for _, r := range rows {
		key := r["thread_ref"].String()
		if thread == nil || thread.ID != key {
			out.Threads = append(out.Threads, AmandaThread{ID: key, Recipient: r["recipient"].String(), BlockReason: a.status.BlockReason, Unread: r["unread"].Int()})
			thread = &out.Threads[len(out.Threads)-1]
		}
		l, err := readLetter(r)
		if err != nil {
			return err
		}
		item := AmandaMessage{ID: strconv.FormatInt(r["id"].Int64(), 10), Direction: r["direction"].String(), At: r["stamp"].Int64(), Body: l.Body, State: r["state"].String()}
		if item.Direction == "in" {
			item.State = "received"
			thread.Subject = replySubject(l.Subject)
			thread.CanReply = a.status.Enabled
		}
		thread.UpdatedAt = item.At
		thread.Messages = append(thread.Messages, item)
	}
	for i := range out.Threads {
		t := &out.Threads[i]
		if last := t.Messages[len(t.Messages)-1]; last.Direction == "in" {
			t.DraftState = "disabled"
		}
		if t.CanReply {
			if err := bulkmail.CheckAmandaReplyTx(ctx, tx, t.Recipient); err != nil {
				t.CanReply = false
				t.BlockReason = "该地址已退订、禁联或存在未核实的记录，无法直接回复。"
			}
		}
	}
	return nil
}
