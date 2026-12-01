package email_template

// Okwhip modification, 2026-12-01: regression for the translation form. The
// browser posts supplier_name/model_id; without explicit p tags the HTTP
// binder left Supplier/Model empty ("The Supplier field is required").

import (
	v1 "billionmail-core/api/email_template/v1"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gogf/gf/v2/frame/g"
	"github.com/gogf/gf/v2/net/ghttp"
)

type bindingProbe struct{}

func (bindingProbe) Translate(ctx context.Context, req *v1.TranslateLanguageReq) (*v1.TranslateLanguageRes, error) {
	return nil, fmt.Errorf("bound supplier=%s model=%s", req.Supplier, req.Model)
}

func TestTranslateRequestBindsSupplierAndModelOverHTTP(t *testing.T) {
	s := g.Server("okwhip-translate-binding")
	s.SetPort(0)
	s.SetDumpRouterMap(false)
	s.SetLogStdout(false)
	s.Group("/api", func(group *ghttp.RouterGroup) {
		group.Middleware(ghttp.MiddlewareHandlerResponse)
		group.Bind(bindingProbe{})
	})
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Shutdown()
	time.Sleep(200 * time.Millisecond)
	body := `{"template_id":2,"source_language":"auto","target_language":"zh-CN","supplier_name":"deepseek","model_id":"deepseek-flash","idempotency_key":"6f9c2a52-3b1e-4c7a-9f0e-1d2c3b4a5f6e"}`
	resp, err := http.Post(fmt.Sprintf("http://127.0.0.1:%d/api/email_template/translate", s.GetListenedPort()), "application/json", strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(out), "bound supplier=deepseek model=deepseek-flash") {
		t.Fatalf("translation request did not bind: %s", out)
	}
}
