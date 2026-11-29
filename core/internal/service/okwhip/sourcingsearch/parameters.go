package sourcingsearch

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"fmt"
	"strings"
)

func publicEmail(r record) (string, *Citation) {
	for _, contact := range r.contacts {
		if contact.Email != "" && contact.EmailSourceURL != "" && (contact.EmailSourceKind == "company_site" || contact.EmailSourceKind == "official_listing") {
			recorded := contact.UpdatedAt
			if recorded == 0 {
				recorded = contact.CreatedAt
			}
			return contact.Email, &Citation{ContactID: contact.ID, SourceURL: contact.EmailSourceURL, RecordedAt: recorded}
		}
	}
	return "", nil
}

func availabilityConditions(r record, filters sourcing.Filters) []Condition {
	items := []Condition{}
	email, emailCitation := publicEmail(r)
	for _, input := range []struct {
		field, mode, value string
		citation           *Citation
	}{{"website", filters.Website, r.company.Domain, r.citation("domain", r.company.Domain)}, {"public_email", filters.PublicEmail, email, emailCitation}} {
		if input.mode == "any" {
			continue
		}
		status, reason := "matched", "存在已记录字段；来源状态单列，不宣称独立核验"
		if input.mode == "missing" {
			reason = "尚未记录（不代表公司没有）"
			if input.value != "" {
				status, reason = "failed", "该字段已有记录"
			}
		} else if input.value == "" {
			status, reason = "unknown", "尚未记录该字段，无法确认符合要求"
		}
		if input.field == "public_email" && input.value != "" && input.citation != nil {
			for _, contact := range r.contacts {
				if contact.ID == input.citation.ContactID && contact.VerificationStatus == "invalid" {
					reason = "已有公开邮箱记录，但核验为无效；存在记录不代表可发信"
				}
			}
		}
		items = append(items, condition(input.field, input.mode, status, input.value, reason, input.citation))
	}
	return items
}

func purchaseConditions(r record, filters sourcing.PurchaseFilters) []Condition {
	items := []Condition{}
	for _, input := range []struct {
		field, requested, actual string
		matched                  bool
	}{{"purchase.from", filters.From, r.company.ShipmentDate, r.company.ShipmentDate >= filters.From}, {"purchase.to", filters.To, r.company.ShipmentDate, r.company.ShipmentDate <= filters.To}} {
		if input.requested == "" {
			continue
		}
		status := "failed"
		if input.actual == "" {
			status = "unknown"
		} else if input.matched {
			status = "matched"
		}
		items = append(items, condition(input.field, input.requested, status, input.actual, "按已记录的单条日期比较；不是完整历史区间内的汇总", r.citation("shipment_date", input.actual)))
	}
	for _, input := range []struct {
		field, source string
		requested     []string
		values        []string
	}{{"purchase.products", "products", filters.Products, r.company.Products}, {"purchase.hs_codes", "hs_codes", filters.HSCodes, r.company.HSCodes}} {
		if len(input.requested) == 0 {
			continue
		}
		status := "failed"
		if len(input.values) == 0 {
			status = "unknown"
		}
		for _, requested := range input.requested {
			for _, actual := range input.values {
				if input.source == "hs_codes" && strings.EqualFold(actual, requested) || input.source == "products" && exactPhrase(actual, requested) {
					status = "matched"
				}
			}
		}
		actual := valueOf(r.company, input.source)
		items = append(items, condition(input.field, strings.Join(input.requested, " | "), status, actual, "比较已记录产品或编码，不推断编码含义或交易规模", r.citation(input.source, actual)))
	}
	if filters.MinShipments > 0 {
		if filters.From != "" || filters.To != "" {
			items = append(items, condition("purchase.min_shipments_in_window", fmt.Sprint(filters.MinShipments), "unsupported", "", "此来源不支持区间内出货次数，未筛选；日期条件仍按记录的单条日期比较", nil))
			return items
		}
		actual := fmt.Sprint(r.company.ShipmentCount)
		citation := r.citation("shipment_count", actual)
		status := "failed"
		if r.company.ShipmentCount == 0 && citation == nil {
			status = "unknown"
		} else if r.company.ShipmentCount >= filters.MinShipments {
			status = "matched"
		}
		items = append(items, condition("purchase.min_shipments", fmt.Sprint(filters.MinShipments), status, actual, "比较记录的出货总次数，不宣称完整历史或固定期间的频率", citation))
	}
	return items
}

func evidenceCompleteness(r record, required []string) int {
	if len(required) == 0 {
		required = []string{"name", "domain", "country", "entity_role", "company_type", "products"}
	}
	seen, cited := map[string]bool{}, 0
	for _, field := range required {
		if field == "website" {
			field = "domain"
		}
		if field == "email" {
			field = "public_email"
		}
		if seen[field] {
			continue
		}
		seen[field] = true
		if field == "email" || field == "public_email" {
			if _, citation := publicEmail(r); citation != nil {
				cited++
			}
			continue
		}
		value := valueOf(r.company, field)
		if value != "" && r.citation(field, value) != nil {
			cited++
		}
	}
	return cited * 100 / len(seen)
}
