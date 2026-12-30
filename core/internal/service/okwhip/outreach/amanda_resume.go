package outreach

// Only the server's definitive, synchronous invalid-recipient verdict may
// advance an unaccepted position. Never infer this from a generic rejection,
// late bounce, or missing HTTP response.
func (r AmandaReceipt) invalidAddress() bool {
	return r.State == "rejected" && r.FailureReason == "invalid_address" && r.Reference != "" && r.SentAt == 0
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
		if r.invalidAddress() {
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
