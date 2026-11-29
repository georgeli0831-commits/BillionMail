package sourcingai

import (
	"billionmail-core/internal/service/okwhip/sourcing"
	"strings"
)

func unknownScore(reason string, fields ...string) SubScore {
	return SubScore{Reason: reason, EvidenceIDs: []int64{}, Unknowns: fields}
}
func scored(value int, reason string, ids []int64) SubScore {
	return SubScore{Value: &value, Reason: reason, EvidenceIDs: ids, Unknowns: []string{}}
}
func dedupeIDs(values []int64) []int64 {
	result := []int64{}
	seen := map[int64]bool{}
	for _, id := range values {
		if id > 0 && !seen[id] {
			seen[id] = true
			result = append(result, id)
		}
	}
	return result
}
func foodType(value string) bool {
	return includes([]string{"foodservice_supplier", "bakery", "cafe", "restaurant_group", "dairy_dessert", "other_food"}, value)
}

// Screen produces separate evidence-backed dimensions. Unknown is nil, not a
// zero score. Classification remains a review suggestion, never an approval.
func Screen(detail sourcing.CompanyDetail, strategy sourcing.Strategy) Screening {
	result := Screening{FoodFit: unknownScore("缺少有来源的餐饮业务证据", "company_type"), PurchaseSignal: unknownScore("缺少相关产品采购证据", "products", "shipment_count"), EvidenceConfidence: unknownScore("尚无可核对的来源事实", "evidence")}
	company := detail.Company
	if company.Status == "excluded" {
		result.Excluded = true
		result.ExclusionReason = "业主已排除"
	}
	if company.DomainSuppressed {
		result.Excluded = true
		result.ExclusionReason = "企业域名在禁止联系名单中"
	}
	if company.EntityRole == "forwarder" || company.EntityRole == "broker" {
		result.Excluded = true
		result.ExclusionReason = "货代或报关行，不能当作采购客户"
	}
	if sourcing.HasExplicitMisuseEvidence(detail.Evidence) {
		result.Excluded = true
		result.ExclusionReason = "存在明确不适合本项目的业务事实"
	}
	if result.Excluded {
		return result
	}
	fields := map[string]bool{}
	facts := []int64{}
	fit := []int64{}
	fitInference := false
	signals := []int64{}
	for _, evidence := range detail.Evidence {
		if evidence.Label == "unknown" {
			continue
		}
		cited := evidence.SourceURL != "" || evidence.ImportBatchID > 0 && evidence.ImportRow >= 2
		if evidence.Label == "inference" {
			cited = len(evidence.BasisEvidenceIDs) > 0
		}
		if !cited {
			continue
		}
		if evidence.Label == "fact" {
			facts = append(facts, evidence.ID)
			fields[evidence.Field] = true
		}
		if evidence.Field == "company_type" && foodType(evidence.Value) {
			fit = append(fit, evidence.ID)
			fitInference = fitInference || evidence.Label == "inference"
		}
		if evidence.Field == "food_fit_reason" && evidence.Label == "inference" {
			fit = append(fit, evidence.ID)
			fitInference = true
		}
		if evidence.Label == "fact" && (evidence.Field == "products" || evidence.Field == "product") {
			value := strings.ToLower(evidence.Value)
			terms := append([]string{"cream charger", "whipped cream", "foodservice", "bakery equipment", "奶油", "餐饮"}, strategy.Config.Products...)
			for _, term := range terms {
				if term != "" && strings.Contains(value, strings.ToLower(term)) {
					signals = append(signals, evidence.ID)
					break
				}
			}
		}
		if evidence.Field == "purchase_signal_reason" && evidence.Label == "inference" {
			signals = append(signals, evidence.ID)
		}
	}
	if len(fit) > 0 {
		value, reason := 85, "餐饮企业类型有来源事实"
		if fitInference {
			value, reason = 60, "含 AI 或人工推断，需业主核对原文"
		}
		result.FoodFit = scored(value, reason, dedupeIDs(fit))
	}
	if len(signals) > 0 {
		result.PurchaseSignal = scored(70, "记录了相关产品信息或有依据的采购推断；不证明采购意向", dedupeIDs(signals))
	}
	if len(facts) > 0 {
		complete := 0
		for _, field := range []string{"name", "domain", "country", "company_type", "entity_role", "products"} {
			if fields[field] {
				complete++
			}
		}
		result.EvidenceConfidence = scored(complete*100/6, "按六项基础字段的有来源事实覆盖率计算；不等同于邮箱有效性", dedupeIDs(facts))
	}
	if company.EntityRole != "buyer" {
		result.FoodFit = unknownScore("企业身份尚未确认，暂不作为买家评分", "entity_role")
		result.PurchaseSignal = unknownScore("先核对企业是否为采购方", "entity_role")
	}
	return result
}
