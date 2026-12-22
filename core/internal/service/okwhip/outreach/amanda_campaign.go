package outreach

import (
	"errors"
	"time"

	"billionmail-core/internal/service/okwhip/bulkmail"
	"billionmail-core/internal/service/okwhip/outreachsmtp"
)

const directMail = "directmail"

var errCampaignWindow = errors.New("发送截止时间必须晚于开始时间，最长 4 小时。已到截止时间的批次请重新审核")

// Version labels are signed alongside the final per-recipient copy. Refuse
// gaps, unbalanced assignments and more than one variant per recipient.
func (d AmandaDraft) validCampaign() bool {
	if d.Channel != "" && d.Channel != directMail {
		return false
	}
	if d.StopAt != 0 && (d.SendAt <= 0 || d.StopAt <= d.SendAt || d.StopAt-d.SendAt > int64(amandaRun/time.Second)) {
		return false
	}
	if d.Variants == nil {
		return true
	}
	if len(d.Variants) != len(d.Recipients) || len(d.Personalized) != len(d.Recipients) {
		return false
	}
	counts := [4]int{}
	for _, v := range d.Variants {
		if len(v) != 1 || v[0] < 'A' || v[0] > 'D' {
			return false
		}
		counts[v[0]-'A']++
	}
	n := 4
	for n > 0 && counts[n-1] == 0 {
		n--
	}
	if n < 2 {
		return false
	}
	lo, hi := counts[0], counts[0]
	for _, c := range counts[:n] {
		lo = min(lo, c)
		hi = max(hi, c)
	}
	return lo > 0 && hi-lo <= 1
}

func (d AmandaDraft) expired(now time.Time) bool {
	return d.StopAt > 0 && now.Unix() >= d.StopAt
}

// Keep the existing account as the conversation, quota and suppression owner.
// The channel changes only the authenticated transport and wire From address.
func (d AmandaDraft) campaignPreview(p *AmandaPreview, grants []bulkmail.Consent) {
	p.Channel, p.StopAt, p.Variants = d.Channel, d.StopAt, d.Variants
	if d.Channel != directMail {
		return
	}
	p.DirectMailFrom = outreachsmtp.DirectMailFrom
	for i, grant := range grants {
		if !grant.Granted() {
			p.MissingSubscriptions = append(p.MissingSubscriptions, i)
		}
	}
	if len(p.MissingSubscriptions) > 0 {
		p.Enabled = false
		p.BlockReason = "DirectMail 仅向已订阅的客户发送。下列邮箱尚无订阅记录。"
		return
	}
	if !p.DirectMailReady {
		p.Enabled = false
		p.BlockReason = "DirectMail 尚未配置完成，当前只能预览。不会改用其他邮箱发送。"
	}
}
