package main

import (
	"strings"
)

const (
	ActionIgnore = "ignore"
	ActionAllow  = "allow"

	KindWord     = "word"
	KindLanguage = "language"
	KindAuthor   = "author"

	OutcomePass   = "pass"
	OutcomeReject = "reject"
	OutcomeAllow  = "allow"
)

// CheckResult is one entry of a mention's filter trace.
type CheckResult struct {
	Check   string `json:"check"`
	Outcome string `json:"outcome"`
	Detail  string `json:"detail"`
	// Checked lists the rule values that were compared.
	Checked []string `json:"checked,omitempty"`
	// RuleIDs are the rules that matched.
	RuleIDs []uint `json:"rule_ids,omitempty"`
}

var ruleGroups = []struct {
	action string
	kind   string
	label  string
}{
	{ActionAllow, KindWord, "Allowed words"},
	{ActionAllow, KindAuthor, "Allowed authors"},
	{ActionAllow, KindLanguage, "Allowed languages"},
	{ActionIgnore, KindLanguage, "Ignored languages"},
	{ActionIgnore, KindWord, "Ignored words"},
	{ActionIgnore, KindAuthor, "Ignored authors"},
}

func (r Rule) matches(c Candidate) bool {
	switch r.Kind {
	case KindWord:
		return strings.Contains(strings.ToLower(c.Title+"\n"+c.Body), strings.ToLower(r.Value))
	case KindAuthor:
		return strings.EqualFold(c.Author, r.Value)
	case KindLanguage:
		return strings.EqualFold(c.Language, r.Value)
	}
	return false
}

// evaluate decides whether a candidate is accepted. Every check runs, so the
// trace explains the decision in full. A match of an allow rule accepts the
// candidate whatever the other checks say.
func evaluate(c Candidate, rules []Rule) (string, []CheckResult) {
	var trace []CheckResult
	for _, group := range ruleGroups {
		result := CheckResult{Check: group.label, Outcome: OutcomePass, Detail: "No match"}
		var matched []string
		for _, rule := range rules {
			if rule.Action != group.action || rule.Kind != group.kind {
				continue
			}
			result.Checked = append(result.Checked, rule.Value)
			if rule.matches(c) {
				matched = append(matched, rule.Value)
				result.RuleIDs = append(result.RuleIDs, rule.ID)
			}
		}
		if len(result.Checked) == 0 {
			continue
		}
		if len(matched) > 0 {
			result.Detail = "Matched " + strings.Join(matched, ", ")
			result.Outcome = OutcomeReject
			if group.action == ActionAllow {
				result.Outcome = OutcomeAllow
			}
		}
		trace = append(trace, result)
	}
	trace = append(trace, c.Checks...)

	status := StatusAccepted
	for _, result := range trace {
		if result.Outcome == OutcomeAllow {
			return StatusAccepted, trace
		}
		if result.Outcome == OutcomeReject {
			status = StatusRejected
		}
	}
	return status, trace
}
