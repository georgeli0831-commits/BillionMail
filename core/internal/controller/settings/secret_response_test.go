package settings

import (
	domainv1 "billionmail-core/api/domains/v1"
	v1 "billionmail-core/api/settings/v1"
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gogf/gf/v2/encoding/gjson"
)

func TestDefaultSystemResponseDoesNotReturnCredentialMaterial(t *testing.T) {
	config := &v1.SystemConfig{AdminPassword: "synthetic-admin-secret", DBPass: "synthetic-db-secret", RedisPass: "synthetic-redis-secret"}
	config.SSL = v1.SSLConfig{KeyData: "synthetic-tls-secret", CertData: "synthetic-public-certificate", Status: true}
	config.BlacklistConfig.AlertSettings = &v1.BlacklistAlertSettings{SMTPPassword: "synthetic-smtp-secret"}
	redactSystemConfig(config)
	for name, marshal := range map[string]func(interface{}) ([]byte, error){"json": json.Marshal, "gjson": gjson.Encode} {
		t.Run(name, func(t *testing.T) {
			data, err := marshal(config)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(data), "-secret") || strings.Contains(string(data), "privateKey") || strings.Contains(string(data), `"api_token"`) {
				t.Fatal("default configuration response contains credential material")
			}
			if !config.SSL.HasKey || !config.BlacklistConfig.AlertSettings.HasSMTPPassword || !strings.Contains(string(data), "synthetic-public-certificate") {
				t.Fatal("redaction lost installed-state/public certificate metadata")
			}
		})
	}
}

func TestCertificateResponseNeverSerializesInternalPrivateKey(t *testing.T) {
	for _, value := range []interface{}{
		v1.SSLConfig{KeyData: "synthetic-private-key", HasKey: true},
		domainv1.CertInfo{KeyPem: "synthetic-private-key", HasKey: true},
	} {
		data, err := json.Marshal(value)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(data), "synthetic-private-key") || strings.Contains(string(data), "key_pem") || strings.Contains(string(data), "privateKey") {
			t.Fatal("internal private key escaped response type")
		}
	}
	var request v1.SetSSLConfigReq
	if err := json.Unmarshal([]byte(`{"certPem":"synthetic-cert","privateKey":"synthetic-new-key"}`), &request); err != nil || request.KeyData != "synthetic-new-key" || request.CertData != "synthetic-cert" {
		t.Fatal("request no longer accepts new certificate pair")
	}
}

func TestEmptyOrMismatchedSSLUpdateIsRejectedBeforeAnyFileMutation(t *testing.T) {
	for _, request := range []*v1.SetSSLConfigReq{{}, {CertData: "synthetic-invalid-cert", KeyData: "synthetic-invalid-key"}} {
		result, err := (&ControllerV1{}).SetSSLConfig(context.Background(), request)
		if err != nil || result.Code != 400 {
			t.Fatalf("invalid update was not rejected: code=%d err=%v", result.Code, err)
		}
	}
}
