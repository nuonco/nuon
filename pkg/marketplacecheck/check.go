// Package marketplacecheck checks a seller's Terraform plans and rendered Kubernetes
// manifests against the rules AWS Marketplace installs enforce in the buyer's account.
package marketplacecheck

import (
	"fmt"
	"strings"
)

type Rule string

const (
	RuleBoundary Rule = "permissions-boundary"
	RuleTag      Rule = "install-tag"
	RuleName     Rule = "naming"
)

type Severity string

const (
	SeverityError Severity = "error"
	// SeverityWarning marks a value the input doesn't show, such as one known after apply.
	SeverityWarning Severity = "warning"
)

type Finding struct {
	Severity Severity `json:"severity"`
	Rule     Rule     `json:"rule"`
	Source   string   `json:"source"`
	Resource string   `json:"resource"`
	Message  string   `json:"message"`
}

type Options struct {
	InstallID string
	TagDomain string
}

func (o Options) tagKey() string { return "install." + o.TagDomain + "/id" }

func (o Options) hasTagPair(list string) bool {
	for _, pair := range strings.Split(list, ",") {
		key, value, _ := strings.Cut(pair, "=")
		if strings.TrimSpace(key) == o.tagKey() && strings.TrimSpace(value) == o.InstallID {
			return true
		}
	}
	return false
}

type Report struct {
	Checked  int       `json:"checked"`
	Findings []Finding `json:"findings"`
}

func (r *Report) Errors() int {
	n := 0
	for _, f := range r.Findings {
		if f.Severity == SeverityError {
			n++
		}
	}
	return n
}

func (r *Report) Merge(other *Report) {
	r.Checked += other.Checked
	r.Findings = append(r.Findings, other.Findings...)
}

func (r *Report) add(severity Severity, rule Rule, source, resource, format string, args ...any) {
	r.Findings = append(r.Findings, Finding{
		Severity: severity, Rule: rule, Source: source, Resource: resource, Message: fmt.Sprintf(format, args...),
	})
}
