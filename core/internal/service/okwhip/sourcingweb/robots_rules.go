package sourcingweb

import (
	"bufio"
	"bytes"
	"regexp"
	"strings"
)

type robotRule struct {
	allow       bool
	specificity int
	expression  *regexp.Regexp
}
type robotGroup struct {
	agents []string
	rules  []robotRule
}

func parseRobots(body []byte) ([]robotRule, error) {
	groups := []robotGroup{}
	current := robotGroup{}
	hasRules := false
	scanner := bufio.NewScanner(bytes.NewReader(bytes.TrimPrefix(body, []byte{0xef, 0xbb, 0xbf})))
	scanner.Buffer(make([]byte, 1024), MaxRobotsBytes+1)
	records := 0
	for scanner.Scan() {
		line := strings.TrimSpace(strings.SplitN(scanner.Text(), "#", 2)[0])
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		key, value = strings.ToLower(strings.TrimSpace(key)), strings.TrimSpace(value)
		if key != "user-agent" && key != "allow" && key != "disallow" {
			continue
		}
		records++
		if records > 2048 {
			return nil, ErrRobotsUnknown
		}
		if key == "user-agent" {
			if hasRules {
				groups = append(groups, current)
				current = robotGroup{}
				hasRules = false
			}
			if value != "" {
				current.agents = append(current.agents, value)
			}
			continue
		}
		if len(current.agents) == 0 {
			continue
		}
		hasRules = true
		if value == "" || strings.ContainsAny(value, "\x00\r\n\t ") {
			continue
		}
		rule, err := compileRule(value, key == "allow")
		if err == nil {
			current.rules = append(current.rules, rule)
		}
	}
	if scanner.Err() != nil {
		return nil, ErrRobotsUnknown
	}
	groups = append(groups, current)
	exact, fallback := []robotRule{}, []robotRule{}
	hasExact := false
	for _, group := range groups {
		matched, wild := false, false
		for _, agent := range group.agents {
			if strings.EqualFold(agent, productToken) {
				matched = true
			}
			if agent == "*" {
				wild = true
			}
		}
		if matched {
			hasExact = true
			exact = append(exact, group.rules...)
		}
		if wild {
			fallback = append(fallback, group.rules...)
		}
	}
	if hasExact {
		return exact, nil
	}
	return fallback, nil
}

func compileRule(pattern string, allow bool) (robotRule, error) {
	end := strings.HasSuffix(pattern, "$")
	if end {
		pattern = strings.TrimSuffix(pattern, "$")
	}
	pattern = normalisePath(pattern)
	parts := strings.Split(pattern, "*")
	for i := range parts {
		parts[i] = regexp.QuoteMeta(parts[i])
	}
	expression := "^" + strings.Join(parts, ".*")
	if end {
		expression += "$"
	}
	compiled, err := regexp.Compile(expression)
	return robotRule{allow: allow, specificity: len(strings.ReplaceAll(pattern, "*", "")), expression: compiled}, err
}

func robotsAllow(rules []robotRule, path string) bool {
	if path == "/robots.txt" {
		return true
	}
	path = normalisePath(path)
	best := -1
	allow := true
	for _, rule := range rules {
		if rule.expression.MatchString(path) && (rule.specificity > best || rule.specificity == best && rule.allow) {
			best, allow = rule.specificity, rule.allow
		}
	}
	return allow
}

// Compare escaped UTF-8 octets; decode only percent-encoded ASCII unreserved
// bytes. Encoded reserved bytes stay encoded, avoiding / versus %2F confusion.
func normalisePath(raw string) string {
	const hex = "0123456789ABCDEF"
	var out strings.Builder
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '%' && i+2 < len(raw) {
			a, b := hexValue(raw[i+1]), hexValue(raw[i+2])
			if a >= 0 && b >= 0 {
				decoded := byte(a*16 + b)
				if unreserved(decoded) {
					out.WriteByte(decoded)
				} else {
					out.WriteByte('%')
					out.WriteByte(hex[a])
					out.WriteByte(hex[b])
				}
				i += 2
				continue
			}
		}
		if c >= 128 {
			out.WriteByte('%')
			out.WriteByte(hex[c>>4])
			out.WriteByte(hex[c&15])
		} else {
			out.WriteByte(c)
		}
	}
	return out.String()
}
func unreserved(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("-._~", rune(c))
}
func hexValue(c byte) int {
	if c >= '0' && c <= '9' {
		return int(c - '0')
	}
	if c >= 'a' && c <= 'f' {
		return int(c - 'a' + 10)
	}
	if c >= 'A' && c <= 'F' {
		return int(c - 'A' + 10)
	}
	return -1
}
