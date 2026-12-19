package agenthttp

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"billionmail-core/internal/service/okwhip/agent"
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/mailhealth"
	"billionmail-core/internal/service/okwhip/mailprovider"
	"billionmail-core/internal/service/okwhip/unsubscribe"
)

func TestMailHealthReadOnlyContract(t *testing.T) {
	for _, flag := range []string{"BILLIONMAIL_OKWHIP_BM4_ENABLED", "BILLIONMAIL_OKWHIP_U1_ENABLED", "BILLIONMAIL_OKWHIP_MCP_ENABLED"} {
		t.Setenv(flag, "true")
	}
	const scope = "get_mail_health_summary"
	for _, flag := range []string{"false", "true"} {
		t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", flag)
		count := 0
		for _, tool := range Tools() {
			if tool.Name != scope {
				continue
			}
			count++
			if tool.Annotations["readOnlyHint"] != true || tool.Annotations["openWorldHint"] != false || tool.Annotations["destructiveHint"] != false || !reflect.DeepEqual(tool.InputSchema, object(map[string]any{})) {
				t.Fatal("mail health must be a closed, argument-free aggregate")
			}
		}
		if (flag == "true" && count != 1) || (flag == "false" && count != 0) {
			t.Fatal("unexpected catalog count", flag, count)
		}
	}
	for _, input := range []string{"null", "[]", `{"recipient":"buyer@example.invalid"}`, `{"resume":true}`, `{"mailbox":"example"}`} {
		result, wrote, err := run(context.Background(), nil, authz.Principal{}, agent.Call{}, scope, json.RawMessage(input))
		if result != nil || wrote || !errors.Is(err, agent.ErrInvalid) {
			t.Fatalf("accepted nonempty or invalid arguments: %s, %v", input, err)
		}
	}
	result, wrote, err := run(context.Background(), nil, authz.Principal{}, agent.Call{}, scope, json.RawMessage("{}"))
	if result != nil || wrote || !errors.Is(err, authz.ErrActionDenied) {
		t.Fatal("aggregate bypassed scope check", err)
	}
}

func TestMailHealthRemoteScopeAndAudit(t *testing.T) {
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "false")
	f := newHTTPFixture(t)
	legacy, err := issueRemote(f, "claude-remote", readOnlyBasics, 7)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "true")
	const scope = string(authz.MailHealthSummary)
	grant, err := issueRemote(f, "codex-remote", []string{scope}, 7)
	if err != nil {
		t.Fatal(err)
	}
	status, body := f.request(t, "GET", CatalogPath, legacy.Token, nil, nil)
	if status != 200 || len(body["tools"].([]any)) != len(readOnlyBasics) {
		t.Fatal("old token changed scope")
	}
	request := call(scope, map[string]any{})
	status, body = f.request(t, "POST", CallPath, legacy.Token, request, nil)
	if status != 403 || body["result"] != nil {
		t.Fatal("token without explicit scope could read new data")
	}
	status, body = f.request(t, "GET", CatalogPath, grant.Token, nil, nil)
	if status != 200 || len(body["tools"].([]any)) != 1 || body["tools"].([]any)[0].(map[string]any)["name"] != scope {
		t.Fatal("grant includes unrelated tools")
	}
	for _, schema := range [][]string{unsubscribe.SchemaStatements(), mailprovider.SchemaStatements(), bulkmail.ConsentSchemaStatements(), bulkmail.CampaignSchemaStatements(), mailhealth.SchemaStatements()} {
		for _, statement := range schema {
			f.exec(t, statement)
		}
	}
	now := time.Now().Unix()
	f.exec(t, `INSERT INTO okwhip_bulk_campaigns
 (review_id,task_id,queued_by,queued_at,fingerprint,request_hash,recipient_count,frozen)
 VALUES (7,7,1,?,'synthetic','synthetic',1,'{"sender":{"email":"sender@example.invalid"},"html":"private-body"}')`, now)
	f.exec(t, `INSERT INTO okwhip_bulk_campaign_recipients (email,task_id,recipient_id)
 VALUES ('buyer@example.invalid',7,1)`)
	f.exec(t, `INSERT INTO okwhip_mail_https_dispatch
 (dispatch_key,message_id,state,provider_id,created_at,updated_at)
 VALUES ('campaign:7:1','private-message','accepted','private-provider',?,?)`, now, now)
	f.exec(t, `INSERT INTO okwhip_mail_feedback (line,reference,kind,mailbox,stamp,actor)
 VALUES ('resend','private-provider','soft_bounce','sender@example.invalid',?,1)`, now)
	status, body = f.request(t, "POST", CallPath, grant.Token, request, nil)
	report, ok := body["result"].(map[string]any)
	if status != 200 || !ok || len(report) != 2 || report["feedback_ready"] == nil || report["rows"] == nil {
		t.Fatal("unexpected mail health summary", status)
	}
	encoded, err := json.Marshal(report)
	if err != nil || strings.Contains(string(encoded), "buyer@") || strings.Contains(string(encoded), "private-") {
		t.Fatal("unexpected recipient or receipt data")
	}
	var senderFound, emptyLineFound bool
	for _, item := range report["rows"].([]any) {
		row := item.(map[string]any)
		if row["mailbox"] == "sender@example.invalid" && row["line"] == "resend" && row["sent_7d"] == float64(1) {
			senderFound = true
			if row["bounce_pct_7d"] != float64(100) || row["unsubscribe_pct_7d"] != float64(0) {
				t.Fatal("incorrect seven-day rates")
			}
		}
		if row["line"] == "outreach" && row["mailbox"] == "" {
			emptyLineFound = true
			if row["bounce_pct_7d"] != nil || row["unsubscribe_pct_7d"] != nil {
				t.Fatal("no sends must not report zero rates")
			}
		}
		for key := range row {
			switch key {
			case "line", "mailbox", "sent_today", "daily_limit", "sent_7d", "bounce_7d", "unsubscribe_7d", "bounce_pct_7d", "unsubscribe_pct_7d", "replies_7d", "paused":
			default:
				t.Fatal("mail health returned an unexpected field", key)
			}
		}
	}
	if !senderFound || !emptyLineFound {
		t.Fatal("missing sender or line aggregates")
	}
	if f.count(t, "SELECT count(*) FROM okwhip_agent_calls WHERE tool=? AND token_id=? AND status='success'", scope, grant.ID) != 1 {
		t.Fatal("summary read was not audited")
	}
	t.Setenv("BILLIONMAIL_OKWHIP_U3_ENABLED", "false")
	status, body = f.request(t, "POST", CallPath, grant.Token, request, nil)
	if status != 403 || body["result"] != nil {
		t.Fatal("disabled feature still callable")
	}
}
