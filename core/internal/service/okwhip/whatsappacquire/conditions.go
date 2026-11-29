package whatsappacquire

import (
	"billionmail-core/internal/service/okwhip/channelcontact"
	"billionmail-core/internal/service/okwhip/sourcingsearch"
	"fmt"
)

func channelCondition(field, term, status, actual, reason string) sourcingsearch.Condition {
	return sourcingsearch.Condition{Field: "channel." + field, Term: term, Status: status, Actual: actual, Reason: reason, EvidenceStatus: "recorded", Evidence: []sourcingsearch.Citation{}}
}

// Positive existence can be established by one valid record. Absence requires
// complete records: rejected/inferred/truncated evidence never proves absence.
func contactCondition(result channelcontact.Result, field, requested string) sourcingsearch.Condition {
	phone, link := false, false
	for _, c := range result.Contacts {
		phone = phone || c.Kind == channelcontact.Phone
		link = link || c.Kind == channelcontact.WhatsAppURL
	}
	uncertain := result.Truncated || len(result.Unknown) > 0
	matched, known := false, true
	switch field + ":" + requested {
	case "availability:whatsapp_link":
		matched = link
		known = link || !uncertain
	case "availability:phone_only":
		matched = phone && !link
		known = link || !uncertain
	case "availability:missing", "provenance:missing":
		matched = len(result.Contacts) == 0
		known = len(result.Contacts) > 0 || !uncertain
	case "provenance:sourced":
		matched = len(result.Contacts) > 0
		known = matched || !uncertain
	}
	status := "failed"
	if matched {
		status = "matched"
	}
	if !known {
		status = "unknown"
	}
	actual := fmt.Sprintf("phone=%t;whatsapp_link=%t;unknown=%d;truncated=%t", phone, link, len(result.Unknown), result.Truncated)
	return channelCondition(field, requested, status, actual, "仅依据有引用的联系方式；文件内容为导入声明，公开性与账号状态未核实")
}

func applyChannel(hit Hit, filters ChannelFilters, evidenceTruncated bool) Hit {
	if hit.Classification == "excluded" {
		return hit
	}
	add := func(c sourcingsearch.Condition) {
		hit.Conditions = append(hit.Conditions, c)
		if c.Status == "failed" {
			hit.Classification = "failed"
		} else if c.Status == "unknown" && hit.Classification == "matched" {
			hit.Classification = "unknown"
		}
	}
	for _, item := range []struct{ field, requested string }{{"availability", filters.Availability}, {"provenance", filters.Provenance}} {
		if item.requested != "any" {
			add(contactCondition(hit.ChannelContacts, item.field, item.requested))
		}
	}
	if filters.Identity != "any" {
		matched := hit.IdentitiesTotal > 0
		if filters.Identity == "unlinked" {
			matched = !matched
		}
		status := "failed"
		if matched {
			status = "matched"
		}
		add(channelCondition("identity", filters.Identity, status, fmt.Sprint(hit.IdentitiesTotal), "按当前公司关联的真实 WhatsApp 身份数量筛选；不推断身份或同意"))
	}
	if filters.Followup != "any" {
		matched := filters.Followup == "open" && hit.Followup.OpenCount > 0 || filters.Followup == "overdue" && hit.Followup.OverdueCount > 0 || filters.Followup == "none" && hit.Followup.OpenCount == 0
		status := "failed"
		if matched {
			status = "matched"
		}
		add(channelCondition("followup", filters.Followup, status, fmt.Sprintf("open=%d;overdue=%d;done=%d", hit.Followup.OpenCount, hit.Followup.OverdueCount, hit.Followup.DoneCount), "按全部关联身份的真实手工跟进任务筛选；无跟进表示没有未完成任务"))
	}
	if evidenceTruncated {
		add(channelCondition("evidence", "complete", "unknown", "", "联系或证据记录达到读取上限，剩余资料未核实"))
	}
	return hit
}
