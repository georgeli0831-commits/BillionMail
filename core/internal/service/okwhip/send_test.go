package okwhip

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type remembered struct {
	ids Identifiers
	at  time.Time
}
type memoryStore struct {
	mu           sync.Mutex
	rows         map[string]remembered
	queued       int64
	failRemember bool
}

func newMemoryStore() *memoryStore { return &memoryStore{rows: make(map[string]remembered)} }
func (s *memoryStore) Find(_ context.Context, fingerprint, externalID string, since time.Time) (Identifiers, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return memoryTransaction{s}.Find(fingerprint, externalID, since)
}
func (s *memoryStore) WithKey(_ context.Context, _, _ string, run func(QueueTransaction) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	queued := s.queued
	err := run(memoryTransaction{s})
	if err != nil {
		s.queued = queued
	}
	return err
}

type memoryTransaction struct{ store *memoryStore }

func (s memoryTransaction) Find(fingerprint, externalID string, since time.Time) (Identifiers, bool, error) {
	row, found := s.store.rows[fingerprint+"/"+externalID]
	return row.ids, found && !row.at.Before(since), nil
}
func (s memoryTransaction) Insert(message QueueMessage) (Identifiers, error) {
	s.store.queued++
	ids := Identifiers{LogID: s.store.queued, MessageID: message.MessageID}
	if message.ExternalID != "" {
		value := message.ExternalID
		ids.ExternalID = &value
	}
	return ids, nil
}
func (s memoryTransaction) Remember(fingerprint, externalID string, ids Identifiers, at time.Time) error {
	if s.store.failRemember {
		return errors.New("synthetic mapping failure")
	}
	s.store.rows[fingerprint+"/"+externalID] = remembered{ids: ids, at: at}
	return nil
}
func sampleMessage() QueueMessage {
	return QueueMessage{APIID: 1, KeyFingerprint: KeyFingerprint("synthetic-key"), Recipient: "buyer@example.invalid",
		Addresser: "sender@example.invalid", ExternalID: "OMS-fixture:1", MessageID: "fixture@example.invalid", Now: time.Unix(1800000000, 0)}
}

func TestFeatureFlagFailsClosed(t *testing.T) {
	for _, value := range []string{"", "false", "TRUE", "1", "true ", " true"} {
		t.Setenv(FeatureFlag, value)
		if Enabled() {
			t.Fatalf("unexpected enable for %q", value)
		}
	}
	t.Setenv(FeatureFlag, "true")
	if !Enabled() {
		t.Fatal("explicit true must enable")
	}
}
func TestExternalIDValidation(t *testing.T) {
	for _, value := range []string{"id", "OMS-ABC_1.2:3", strings.Repeat("a", 64)} {
		if err := ValidateExternalID(value, true); err != nil {
			t.Fatal(err)
		}
	}
	for _, value := range []string{"", strings.Repeat("a", 65), "space here", "line\n", "汉字", "x/y", " x"} {
		if ValidateExternalID(value, true) == nil {
			t.Fatalf("accepted %q", value)
		}
	}
	if err := ValidateExternalID("", false); err != nil {
		t.Fatal(err)
	}
}
func TestConcurrentDuplicateQueuesExactlyOnce(t *testing.T) {
	store := newMemoryStore()
	message := sampleMessage()
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for i := 0; i < 40; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ids, duplicate, err := Enqueue(context.Background(), store, message)
			if err != nil || ids.LogID != 1 || ids.MessageID != message.MessageID {
				t.Errorf("invalid result: %+v %v", ids, err)
			}
			if !duplicate {
				accepted.Add(1)
			}
		}()
	}
	wg.Wait()
	if store.queued != 1 || accepted.Load() != 1 {
		t.Fatalf("queued=%d accepted=%d", store.queued, accepted.Load())
	}
}
func TestDuplicateScopeAndSevenDayExpiry(t *testing.T) {
	store := newMemoryStore()
	message := sampleMessage()
	first, _, err := Enqueue(context.Background(), store, message)
	if err != nil {
		t.Fatal(err)
	}
	message.Now = message.Now.Add(IdempotencyWindow - time.Second)
	duplicate, isDuplicate, err := Enqueue(context.Background(), store, message)
	if err != nil || !isDuplicate || duplicate.LogID != first.LogID {
		t.Fatal("duplicate did not preserve first identifiers")
	}
	message.Now = message.Now.Add(2 * time.Second)
	if _, duplicate, err := Enqueue(context.Background(), store, message); err != nil || duplicate {
		t.Fatal("expired mapping was reused")
	}
	message.KeyFingerprint = KeyFingerprint("different-synthetic-key")
	if _, duplicate, err := Enqueue(context.Background(), store, message); err != nil || duplicate {
		t.Fatal("keys must have separate scopes")
	}
	if store.queued != 3 {
		t.Fatalf("queued=%d", store.queued)
	}
}
func TestNoExternalIDDoesNotDeduplicateAndReturnsNull(t *testing.T) {
	store := newMemoryStore()
	message := sampleMessage()
	message.ExternalID = ""
	for i := 0; i < 2; i++ {
		ids, duplicate, err := Enqueue(context.Background(), store, message)
		if err != nil || duplicate || ids.ExternalID != nil {
			t.Fatal("legacy no-id semantics changed")
		}
		body, _ := json.Marshal(ids)
		if !strings.Contains(string(body), `"external_id":null`) {
			t.Fatalf("wrong response %s", body)
		}
	}
	if store.queued != 2 {
		t.Fatal("no-id calls were deduplicated")
	}
}
func TestMappingFailureRollsBackAndDoesNotReportAccepted(t *testing.T) {
	store := newMemoryStore()
	store.failRemember = true
	ids, duplicate, err := Enqueue(context.Background(), store, sampleMessage())
	if err == nil || ids.LogID != 0 || duplicate || store.queued != 0 {
		t.Fatal("failed transaction leaked accepted state")
	}
}
func TestSendManyValidatesAllBeforeQueueing(t *testing.T) {
	valid := Item{Recipient: "buyer@example.invalid", ExternalID: "fixture"}
	for _, items := range [][]Item{nil, make([]Item, 101), {valid, {Recipient: "invalid", ExternalID: "bad"}}, {valid, {Recipient: "next@example.invalid", ExternalID: ""}}} {
		calls := 0
		_, err := SendMany(context.Background(), items, func(context.Context, Item) ItemResult { calls++; return ItemResult{OK: true} })
		if err == nil || calls != 0 {
			t.Fatalf("invalid batch queued %d calls", calls)
		}
	}
}
func TestSendManyPersonalizationAndPerItemUnsubscribeFailure(t *testing.T) {
	items := []Item{{Recipient: "one@example.invalid", ExternalID: "one", Attribs: map[string]string{"opening": "First"}},
		{Recipient: "blocked@example.invalid", ExternalID: "blocked"}, {Recipient: "three@example.invalid", ExternalID: "three", Attribs: map[string]string{"opening": "Third"}}}
	results, err := SendMany(context.Background(), items, func(_ context.Context, item Item) ItemResult {
		if item.Recipient == "blocked@example.invalid" {
			return ItemResult{Code: 1003, Error: "unsubscribed"}
		}
		if item.Attribs["opening"] == "" {
			t.Error("personalization lost")
		}
		return ItemResult{OK: true, LogID: 1, MessageID: item.ExternalID + "@example.invalid"}
	})
	if err != nil || len(results) != 3 || !results[0].OK || results[1].OK || results[1].Code != 1003 || !results[2].OK {
		t.Fatalf("unexpected results %+v %v", results, err)
	}
	body, _ := json.Marshal(results)
	for _, key := range []string{`"external_id"`, `"ok"`, `"code"`, `"log_id"`, `"message_id"`, `"error"`} {
		if !strings.Contains(string(body), key) {
			t.Fatalf("missing result field %s", key)
		}
	}
}
func TestFingerprintHasNoRawKey(t *testing.T) {
	value := KeyFingerprint("synthetic-credential-that-must-not-be-stored")
	if len(value) != 64 || strings.Contains(value, "synthetic") {
		t.Fatal("not a digest")
	}
}
