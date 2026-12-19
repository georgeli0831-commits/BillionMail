package sourcingai

import (
	"billionmail-core/internal/service/okwhip/authz"
	"billionmail-core/internal/service/okwhip/sourcing"
	"billionmail-core/internal/service/okwhip/sourcingweb"
	"context"
	"errors"
	"net/url"
	"strings"
)

func requiredFields(j job) []string {
	if j.Input.TargetChannel == targetWhatsApp {
		return []string{"company_type", "entity_role", "products", "whatsapp_url", "phone"}
	}
	if len(j.Strategy.Config.RequiredFields) > 0 {
		return j.Strategy.Config.RequiredFields
	}
	return []string{"company_type", "entity_role", "products", "email"}
}
func filled(detail sourcing.CompanyDetail, field string) bool {
	if field == "email" {
		for _, contact := range detail.Contacts {
			if contact.EmailSourceURL != "" {
				return true
			}
		}
	}
	for _, entry := range detail.Evidence {
		if !entry.ImportReferenceInvalid && entry.Field == field && entry.Label != "unknown" && strings.TrimSpace(entry.Value) != "" && !strings.EqualFold(strings.TrimSpace(entry.Value), "unknown") && (entry.SourceURL != "" || entry.ImportBatchID > 0 || len(entry.BasisEvidenceIDs) > 0) {
			return true
		}
	}
	return false
}
func complete(detail sourcing.CompanyDetail, j job) bool {
	for _, field := range requiredFields(j) {
		if !filledForTarget(detail, field, j.Input.TargetChannel) {
			return false
		}
	}
	return true
}
func sourceURLs(j job, company sourcing.Company) []string {
	for _, entry := range j.Input.URLs {
		if entry.CompanyID == company.ID {
			return append([]string{}, entry.URLs...)
		}
	}
	if company.Domain == "" {
		return []string{}
	}
	base := "https://" + company.Domain
	urls := []string{}
	for _, path := range DefaultResearchPaths {
		urls = append(urls, base+path)
	}
	return urls
}

// DefaultResearchPaths are fetched for a company without explicit URLs.
var DefaultResearchPaths = []string{"/", "/contact", "/about"}

func (s *Store) researchCompany(ctx context.Context, j job, snapshot companySnapshot) (CompanyResult, error) {
	result := CompanyResult{CompanyID: snapshot.ID, CompanyVersion: snapshot.Version, ResultVersion: snapshot.Version, Name: snapshot.Name, Status: "success", Findings: []Finding{}, FilterResult: unknownFilters()}
	detail, err := sourcing.NewStore(s.DB).GetCompany(ctx, snapshot.ID)
	if err != nil {
		return result, err
	}
	if detail.Company.Version != snapshot.Version {
		return result, sourcing.ErrConflict
	}
	if stop, err := updateEvaluation(detail, j, &result); err != nil || stop {
		return result, err
	}
	if j.Input.Mode == "screen" {
		result.Status = "rules_only"
		return result, nil
	}
	if complete(detail, j) {
		result.Status = "already_complete"
		return result, nil
	}
	if !ResearchEnabled() {
		return result, ErrNotConfigured
	}
	model, err := s.loadModel(j.Input.SupplierName, j.Input.ModelID)
	if err != nil {
		return result, err
	}
	urls := sourceURLs(j, detail.Company)
	if len(urls) == 0 {
		result.Status = "unknown"
		result.ErrorCode = "NO_COMPANY_URL"
		return result, nil
	}
	seen := map[string]bool{}
	failures := 0
	modelAnswered, usableOutput := false, false
	for _, raw := range urls {
		current, stop, err := s.refreshEvaluation(ctx, j, detail, &result)
		if err != nil || stop {
			return result, err
		}
		detail = current
		if complete(detail, j) {
			break
		}
		if seen[raw] {
			continue
		}
		seen[raw] = true
		budget, err := s.currentBudget(ctx, j)
		if err != nil {
			return result, err
		}
		if budget.UsageUncertain {
			return result, ErrUsage
		}
		if budget.ModelCalls >= budget.MaxModelCalls {
			return result, ErrBudget
		}
		if err := s.reservePage(ctx, j); err != nil {
			return result, err
		}
		result.PagesUsed++
		page, err := s.fetch(ctx, raw, func(ctx context.Context) error { return s.reserveHTTP(ctx, j) })
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, ErrBudget) {
				return result, err
			}
			failures++
			result.ErrorCode = safeCode(err)
			result.OutputErrorReason = ""
			continue
		}
		current, stop, err = s.refreshEvaluation(ctx, j, detail, &result)
		if err != nil || stop {
			return result, err
		}
		detail = current
		unchanged, err := s.cacheUnchanged(ctx, j, snapshot.ID, page.SourceURL, page.ContentHash)
		if err != nil {
			return result, err
		}
		if unchanged {
			result.UnchangedPages++
			continue
		}
		request, promptPages, err := fitPromptForTarget(model, detail.Company.Name, []sourcingweb.Page{page}, budget, j.Input.TargetChannel)
		if err != nil {
			return result, err
		}
		reservation, err := s.reserveModel(ctx, j, request)
		if err != nil {
			return result, err
		}
		if err := s.alive(ctx, j); err != nil {
			return result, err
		}
		response, callErr := s.modelCall(ctx, model, request)
		usageErr := s.settleModel(ctx, j, reservation, request.MaxOutput, response, callErr)
		if ctx.Err() != nil {
			return result, ctx.Err()
		}
		if usageErr != nil {
			return result, usageErr
		}
		if callErr != nil {
			return result, callErr
		}
		modelAnswered = true
		validated, err := request.validate(response.Content, promptPages, j.Input.TargetChannel, detail.Company.Domain)
		result.OutputWarnings = mergeOutputWarnings(result.OutputWarnings, validated.Warnings)
		if err != nil {
			return result, err
		}
		if len(result.OutputWarnings) > 0 && (result.ErrorCode == "" || result.ErrorCode == modelOutputPartial) {
			result.ErrorCode = modelOutputPartial
			result.OutputErrorReason = result.OutputWarnings[0].Reason
		}
		for index, finding := range validated.Findings {
			critical := sourcing.HasExplicitMisuseEvidence([]sourcing.Evidence{{EvidenceInput: sourcing.EvidenceInput{Field: finding.Field, Value: finding.Value, Label: finding.Label}}})
			identityReview := finding.Field == "entity_role" && (finding.Value == "forwarder" || finding.Value == "broker")
			if finding.Label != "unknown" && filledForTarget(detail, finding.Field, j.Input.TargetChannel) && !critical && !identityReview {
				usableOutput = true
				continue
			}
			updated, applied, err := s.addFinding(ctx, j, detail, finding, result.PagesUsed*10+index)
			if err != nil {
				return result, err
			}
			detail = updated
			result.ResultVersion = detail.Company.Version
			result.Findings = mergeFinding(result.Findings, applied)
			usableOutput = usableOutput || applied.Label != "unknown"
			if stop, err := updateEvaluation(detail, j, &result); err != nil || stop {
				return result, err
			}
			if applied.Field == "entity_role" && (applied.Value == "forwarder" || applied.Value == "broker") {
				result.Status = "unknown"
				result.ErrorCode = "IDENTITY_REVIEW_REQUIRED"
				result.OutputErrorReason = ""
				return result, nil
			}
		}
		if err := s.saveCache(ctx, j, snapshot.ID, page.SourceURL, page.ContentHash, page.RetrievedAt); err != nil {
			return result, err
		}
	}
	if stop, err := updateEvaluation(detail, j, &result); err != nil || stop {
		return result, err
	}
	if !complete(detail, j) {
		result.Status = "unknown"
	}
	if failures > 0 && len(result.Findings) == 0 {
		result.Status = "partial"
	}
	if len(result.OutputWarnings) > 0 && !usableOutput {
		result.Findings = nil
		return result, invalidOutput(result.OutputWarnings[0].Reason)
	}
	if len(result.OutputWarnings) > 0 && result.Status != "filtered_out" && !result.Screening.Excluded {
		result.Status = "partial"
		if result.ErrorCode == "" || result.ErrorCode == modelOutputPartial {
			result.ErrorCode = modelOutputPartial
			result.OutputErrorReason = result.OutputWarnings[0].Reason
		}
	} else if modelAnswered && !usableOutput {
		result.Status = "unknown"
		result.ErrorCode = modelNoUsableFindings
	}
	return result, nil
}

func fitPrompt(model modelConfig, name string, pages []sourcingweb.Page, budget Budget) (modelRequest, []sourcingweb.Page, error) {
	return fitPromptForTarget(model, name, pages, budget, "")
}

func fitPromptForTarget(model modelConfig, name string, pages []sourcingweb.Page, budget Budget, target string) (modelRequest, []sourcingweb.Page, error) {
	output := model.MaxOutput
	if output > researchMaxOutput {
		output = researchMaxOutput
	}
	if output < 128 {
		return modelRequest{}, nil, ErrBudget
	}
	available := budget.MaxTokens - budget.ReservedTokens - output - 1024
	if available < 1024 {
		return modelRequest{}, nil, ErrBudget
	}
	copyPages := append([]sourcingweb.Page{}, pages...)
	for cap := 12000; cap >= 64; cap /= 2 {
		for index := range copyPages {
			copyPages[index].Text = cutBytes(pages[index].Text, cap)
		}
		var request modelRequest
		if strings.EqualFold(model.Supplier, "deepseek") && len(copyPages) == 1 {
			request = evidencePrompt(name, copyPages[0], output, target)
		} else {
			request = modelPromptForTarget(name, copyPages, output, target)
		}
		if request.reservation() <= budget.MaxTokens-budget.ReservedTokens {
			return request, copyPages, nil
		}
	}
	return modelRequest{}, nil, ErrBudget
}

func safeCode(err error) string {
	switch {
	case errors.Is(err, context.Canceled):
		return "CANCELLED"
	case errors.Is(err, context.DeadlineExceeded):
		return "TIMEOUT"
	case errors.Is(err, authz.ErrActionDenied):
		return "AUTHORIZATION_CHANGED"
	case errors.Is(err, ErrBudget):
		return "BUDGET_REACHED"
	case errors.Is(err, ErrUsage):
		return "USAGE_UNCERTAIN"
	case errors.Is(err, ErrOutputTruncated):
		return "MODEL_OUTPUT_TRUNCATED"
	case errors.Is(err, sourcing.ErrConflict), errors.Is(err, ErrConflict):
		return "VERSION_CONFLICT"
	case errors.Is(err, ErrNotConfigured):
		return "NOT_CONFIGURED"
	case errors.Is(err, ErrDisabled):
		return "FEATURE_DISABLED"
	case errors.Is(err, sourcingweb.ErrRobotsDenied):
		return "ROBOTS_DENIED"
	case errors.Is(err, sourcingweb.ErrRobotsUnknown):
		return "ROBOTS_UNAVAILABLE"
	case errors.Is(err, sourcingweb.ErrURL), errors.Is(err, sourcingweb.ErrAddress):
		return "SOURCE_REFUSED"
	case errors.Is(err, ErrInvalid):
		return "MODEL_OUTPUT_INVALID"
	default:
		return "SERVICE_UNAVAILABLE"
	}
}

func normalizeURL(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.Fragment = ""
	u.Host = strings.ToLower(u.Host)
	return u.String()
}
