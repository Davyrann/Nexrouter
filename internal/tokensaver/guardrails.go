package tokensaver

import (
	"fmt"
	"net/http"
	"regexp"
	"strings"

	"nexroute/internal/storage"
)

// Detector describes a built-in or custom PII/secret regex detector.
type Detector struct {
	ID    string
	Kind  string // "secret" | "pii"
	Label string
	Re    *regexp.Regexp
}

var builtinDetectors = map[string]Detector{
	"openai_key": {
		ID:    "openai_key",
		Kind:  "secret",
		Label: "OPENAI_KEY",
		Re:    regexp.MustCompile(`\bsk-(?:proj-)?[A-Za-z0-9_-]{20,}\b`),
	},
	"anthropic_key": {
		ID:    "anthropic_key",
		Kind:  "secret",
		Label: "ANTHROPIC_KEY",
		Re:    regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}\b`),
	},
	"aws_key": {
		ID:    "aws_key",
		Kind:  "secret",
		Label: "AWS_KEY",
		Re:    regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`),
	},
	"private_key": {
		ID:    "private_key",
		Kind:  "secret",
		Label: "PRIVATE_KEY",
		Re:    regexp.MustCompile(`-----BEGIN (?:RSA |EC |OPENSSH |DSA )?PRIVATE KEY-----`),
	},
	"credit_card": {
		ID:    "credit_card",
		Kind:  "pii",
		Label: "CREDIT_CARD",
		Re:    regexp.MustCompile(`\b(?:\d[ -]*?){13,16}\b`),
	},
	"ssn": {
		ID:    "ssn",
		Kind:  "pii",
		Label: "SSN",
		Re:    regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`),
	},
	"email": {
		ID:    "email",
		Kind:  "pii",
		Label: "EMAIL",
		Re:    regexp.MustCompile(`\b[A-Za-z0-9._%+\-]+@[A-Za-z0-9.\-]+\.[A-Za-z]{2,}\b`),
	},
}

// Finding represents one guardrail match (without exposing the raw matched secret).
type Finding struct {
	PolicyID   string `json:"policyId"`
	PolicyName string `json:"policyName"`
	DetectorID string `json:"detectorId"`
	Action     string `json:"action"`
	Count      int    `json:"count"`
}

// GuardrailResult is returned by EvaluateInbound.
type GuardrailResult struct {
	Blocked           bool
	HTTPStatus        int
	Reason            string
	Findings          []Finding
	MaskedCount       int
	NeedsOutboundMask bool
}

type compiledPolicy struct {
	policy   storage.GuardrailPolicy
	detector Detector
}

func compilePolicies(policies []storage.GuardrailPolicy) []compiledPolicy {
	var out []compiledPolicy
	for _, p := range policies {
		if !p.Enabled || p.Action == "" || p.Action == "allow" {
			continue
		}
		detID := strings.ToLower(strings.TrimSpace(p.Detector))
		if d, ok := builtinDetectors[detID]; ok {
			out = append(out, compiledPolicy{policy: p, detector: d})
			continue
		}
		if detID == "all" || detID == "*" {
			for _, d := range builtinDetectors {
				out = append(out, compiledPolicy{policy: p, detector: d})
			}
			continue
		}
		if strings.TrimSpace(p.Pattern) != "" {
			if re, err := regexp.Compile(p.Pattern); err == nil {
				lbl := strings.ToUpper(strings.TrimSpace(p.Label))
				if lbl == "" {
					lbl = strings.ToUpper(strings.TrimSpace(p.Name))
				}
				if lbl == "" {
					lbl = "CUSTOM"
				}
				out = append(out, compiledPolicy{
					policy: p,
					detector: Detector{
						ID:    "custom:" + p.ID,
						Kind:  "pii",
						Label: lbl,
						Re:    re,
					},
				})
			}
		}
	}
	return out
}

// EvaluateInbound scans (and masks in-place when action=="mask") all text fields in payload.
// If any policy with action=="block" matches, Blocked is true with HTTPStatus 451.
func EvaluateInbound(policies []storage.GuardrailPolicy, payload map[string]any) GuardrailResult {
	compiled := compilePolicies(policies)
	if len(compiled) == 0 || payload == nil {
		return GuardrailResult{}
	}

	var res GuardrailResult
	for _, cp := range compiled {
		if cp.policy.Action == "mask" {
			res.NeedsOutboundMask = true
		}
	}

	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case string:
			cur := x
			for _, cp := range compiled {
				matches := cp.detector.Re.FindAllStringIndex(cur, -1)
				if len(matches) == 0 {
					continue
				}
				res.Findings = append(res.Findings, Finding{
					PolicyID:   cp.policy.ID,
					PolicyName: cp.policy.Name,
					DetectorID: cp.detector.ID,
					Action:     cp.policy.Action,
					Count:      len(matches),
				})
				switch cp.policy.Action {
				case "block":
					res.Blocked = true
					res.HTTPStatus = http.StatusUnavailableForLegalReasons // 451
					res.Reason = fmt.Sprintf("Blocked by guardrail policy %q (%s)", cp.policy.Name, cp.detector.Label)
				case "mask":
					cur = cp.detector.Re.ReplaceAllString(cur, "[REDACTED "+cp.detector.Label+"]")
					res.MaskedCount += len(matches)
				}
			}
			return cur
		case []any:
			for i := range x {
				x[i] = walk(x[i])
			}
			return x
		case map[string]any:
			for k, val := range x {
				// Skip metadata keys that are not user prompt content.
				if k == "model" || k == "role" || k == "type" || k == "tool_call_id" || k == "id" {
					continue
				}
				x[k] = walk(val)
			}
			return x
		default:
			return v
		}
	}

	walk(payload)
	return res
}

// MaskString redacts outbound text/SSE deltas according to active mask policies.
func MaskString(policies []storage.GuardrailPolicy, text string) (string, int) {
	if text == "" || len(policies) == 0 {
		return text, 0
	}
	compiled := compilePolicies(policies)
	cur := text
	total := 0
	for _, cp := range compiled {
		if cp.policy.Action != "mask" {
			continue
		}
		matches := cp.detector.Re.FindAllStringIndex(cur, -1)
		if len(matches) == 0 {
			continue
		}
		cur = cp.detector.Re.ReplaceAllString(cur, "[REDACTED "+cp.detector.Label+"]")
		total += len(matches)
	}
	return cur, total
}
