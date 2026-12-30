package outreach

import "time"

const activeIdleTimeout = time.Hour

// Keep the original signed expiry. A continuation is valid only if this same
// approval started while fresh and the immediately preceding envelope recently
// finished. Neither unrelated traffic nor re-opening a page renews the window.
// dispatchOne still verifies the whole prefix and recomputes the signed review.
func (st AmandaStatus) manualWindow(proof string, index int, now time.Time) (int64, int64, error) {
	if index == 0 {
		expiry, err := checkExpiry(proof, now, amandaTTL)
		return expiry, expiry, err
	}
	first, previous := amandaReference(proof, 0), amandaReference(proof, index-1)
	var started, finished int64
	for _, r := range st.Receipts {
		if r.Reference == first {
			started = r.startedAt
		}
		if r.Reference == previous && (r.accepted() || r.skippableFailure()) {
			finished = r.finishedAt
		}
	}
	if started <= 0 || finished < started || finished > ceilSecond(now) {
		return 0, 0, ErrPreview
	}
	// The mandatory pacing wait is never charged to the inactivity timeout.
	deadline := finished + int64(st.IntervalSeconds) + int64(activeIdleTimeout/time.Second)
	if now.Unix() >= deadline {
		return 0, 0, ErrPreview
	}
	expiry, err := checkExpiry(proof, time.Unix(started, 0), amandaTTL)
	return expiry, deadline, err
}

// Only a definitive invalid-recipient verdict suppresses an address.
func (r AmandaReceipt) invalidAddress() bool {
	return r.State == "rejected" && r.FailureReason == "invalid_address" && r.Reference != "" && r.SentAt == 0
}

// Never advance on an ambiguous rejection, a provider block or a lost
// response. Only recipient-specific failures can be skipped. The ledger
// must say so too when we validate the prefix before the next envelope.
func (r AmandaReceipt) skippableFailure() bool {
	if r.RepliedAt != 0 {
		return false
	}
	if r.invalidAddress() {
		return r.BounceReason == "invalid_address" || (r.BounceReason == "" && r.BouncedAt == 0)
	}
	return r.Channel == "" && r.State == "rejected" && r.FailureReason == "recipient_rejected" &&
		r.Reference != "" && r.SentAt == 0 && r.BouncedAt == 0 && r.BounceReason == ""
}

// Rebuild every earlier position from the immutable proof and the matching
// ledger row. This does not exempt later addresses from any delivery checks.
func checkedPrefix(receipts []AmandaReceipt, proof string, recipients []string) ([]string, int, error) {
	byRef := make(map[string]AmandaReceipt, len(receipts))
	for _, r := range receipts {
		byRef[r.Reference] = r
	}
	skipped := 0
	prefix := make([]string, len(recipients))
	for i, addr := range recipients {
		ref := amandaReference(proof, i)
		r, ok := byRef[ref]
		if !ok || r.Recipient != addr {
			return nil, 0, ErrPreview
		}
		if r.skippableFailure() {
			skipped++
		} else if !r.accepted() {
			return nil, 0, ErrPreview
		}
		prefix[i] = ref
	}
	return prefix, skipped, nil
}

func (r AmandaReceipt) stopReason() string {
	switch r.FailureReason {
	case "transport":
		return "邮箱连接异常，已停止。请先核对邮箱发信日志。"
	case "auth_failed":
		return "邮箱登录失败，已停止。请检查发件设置。"
	case "ali_frequency":
		return "邮箱限制了发送频率。已暂停，请核对回执。"
	case "ali_spam":
		return "邮箱拦截了这封邮件。已暂停，请核对内容和发信渠道。"
	case "configuration":
		return "发件设置不可用，已停止。请检查发件设置。"
	case "rejected":
		return "邮件未获受理，已停止。请核对邮箱发信日志。"
	default:
		return "邮箱未确认受理，请核对回执，避免重复发送。"
	}
}
