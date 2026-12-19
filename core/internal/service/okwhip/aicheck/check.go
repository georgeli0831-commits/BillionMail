// Package aicheck is the explicit operator-only synthetic check. It has no
// route, worker, database handle, caller-supplied prompt or configurable limit.
package aicheck

import (
	"context"
	"encoding/json"
	"io"
	"strings"
	"time"

	"billionmail-core/internal/service/askai"
	"billionmail-core/internal/service/brokerhttp"
	"billionmail-core/internal/service/email_template"
	"billionmail-core/internal/service/okwhip/customeraudit"
	"billionmail-core/internal/service/okwhip/outreach"
	"billionmail-core/internal/service/okwhip/sourcingai"
)

const command = "okwhip-check-ai"

type report struct {
	OK            bool   `json:"ok"`
	Research      bool   `json:"research"`
	Amanda        bool   `json:"amanda"`
	Template      bool   `json:"template"`
	Translation   bool   `json:"translation"`
	Audit         bool   `json:"audit"`
	Error         string `json:"error,omitempty"`
	ResearchError string `json:"research_error,omitempty"`
}

type probe func(context.Context, string) bool

type checks struct {
	model                                func() (string, error)
	ready                                func(string) bool
	research                             func(context.Context, string) (bool, string)
	amanda, template, translation, audit probe
}

// Run handles this command before normal startup. Malformed invocations of
// the command are terminal too, so they cannot start the application server.
func Run(args []string, out io.Writer) (handled bool, exitCode int) {
	return run(context.Background(), args, out, checks{
		model: outreach.DeepSeekModel, ready: askai.SyntheticDeepSeekReady,
		research: sourcingai.ProbeDeepSeekResearch, amanda: outreach.ProbeAmandaCopy,
		template: askai.ProbeHTMLTemplate, translation: email_template.ProbeTranslation, audit: customeraudit.ProbeDuplicate,
	})
}

func run(ctx context.Context, args []string, out io.Writer, c checks) (bool, int) {
	if len(args) != 3 || args[0] != command || args[1] != "--synthetic-only" || args[2] != "--max-calls=5" {
		for _, arg := range args {
			if strings.HasPrefix(arg, command) || strings.HasPrefix(arg, "--synthetic-only") || strings.HasPrefix(arg, "--max-calls") {
				_ = json.NewEncoder(out).Encode(report{Error: "INVALID_ARGUMENTS"})
				return true, 2
			}
		}
		return false, 0
	}
	result := c.execute(ctx)
	if err := json.NewEncoder(out).Encode(result); err != nil || !result.OK {
		return true, 1
	}
	return true, 0
}

func (c checks) execute(ctx context.Context) (r report) {
	// Never echo a config error, panic, remote response or model identifier.
	defer func() {
		if recover() != nil {
			r = report{Error: "CHECK_FAILED"}
		}
	}()
	if !brokerhttp.Enabled() {
		return report{Error: "BROKER_DISABLED"}
	}
	model, err := c.model()
	if err != nil || model == "" || !c.ready(model) {
		return report{Error: "NOT_CONFIGURED"}
	}
	// Fixed sequence, no retries or model discovery. Each probe has exactly
	// one possible request and a failed probe cannot spend a second call.
	steps := [5]struct {
		check probe
		ok    *bool
	}{
		{func(ctx context.Context, model string) bool {
			ok, code := c.research(ctx, model)
			if !ok {
				r.ResearchError = researchError(code)
			}
			return ok
		}, &r.Research},
		{c.amanda, &r.Amanda},
		{c.template, &r.Template},
		{c.translation, &r.Translation},
		{c.audit, &r.Audit},
	}
	for _, step := range steps {
		if ctx.Err() != nil {
			r.Error = "CANCELLED"
			return r
		}
		*step.ok = step.check.once(ctx, model)
	}
	r.OK = r.Research && r.Amanda && r.Template && r.Translation && r.Audit
	return r
}

func (p probe) once(ctx context.Context, model string) bool {
	call, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	return p(call, model) && call.Err() == nil
}

func researchError(code string) string {
	switch code {
	case "CANCELLED", "TIMEOUT", "BUDGET_REACHED", "USAGE_UNCERTAIN", "MODEL_OUTPUT_TRUNCATED", "NOT_CONFIGURED",
		"FEATURE_DISABLED", "MODEL_OUTPUT_INVALID", "SERVICE_UNAVAILABLE", "MODEL_OUTPUT_PARTIAL", "MODEL_NO_USABLE_FINDINGS":
		return code
	}
	return "CHECK_FAILED"
}
