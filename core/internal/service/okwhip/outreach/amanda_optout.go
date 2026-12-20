package outreach

import (
	"regexp"
	"strings"
)

// A loose keyword match can hold automation, but only a direct request from
// the sender's own text may create a cross-channel suppression. Do not infer
// consent withdrawal from a rejection of the current offer.
var (
	quotedStart   = regexp.MustCompile(`(?i)^(?:>|--$|[-_]{3,}|on .+ wrote:|(?:from|sent|发件人|原始邮件|发送时间)[:：]|在.+写道[:：]|to stop receiving these emails\b)`)
	bareOptOut    = regexp.MustCompile(`(?i)^(?:unsubscribe|stop|opt[ -]?out|退订|取消订阅)[.!。！ ]*$`)
	optOutCommand = regexp.MustCompile(`(?i)^(?:(?:please|kindly)[, ]+)?(?:` +
		`unsubscribe(?: me| us)?|opt[ -]?out|no more (?:mail|emails)|` +
		`stop(?: (?:emailing|contacting) (?:me|us)| sending (?:me |us )?(?:emails|mail|messages))?|` +
		`remove (?:me|us|my email|my address)(?: from (?:your|the|this) (?:mailing |email )?list)?|` +
		`(?:do not|don't|don’t|never) (?:email|contact|message)(?: me| us)?(?: again| anymore)?|` +
		`请?(?:退订|取消订阅|(?:不要|勿)再?(?:联系(?:我|我们)?|发邮件给我|发送邮件)|勿扰|停止发送邮件)` +
		`)(?:[,， ]+(?:please|thanks|thank you|谢谢))?[.!。！,， ]*$`)
)

func explicitOptOut(l letter) bool {
	if optOutCommand.MatchString(strings.TrimSpace(l.Subject)) {
		return true
	}
	first := true
	for _, line := range strings.Split(l.Body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if quotedStart.MatchString(line) {
			break
		}
		// An isolated link label below other content can belong to an
		// unmarked footer. Keep it for review without blocking the address.
		if optOutCommand.MatchString(line) && (first || !bareOptOut.MatchString(line)) {
			return true
		}
		first = false
	}
	return false
}
