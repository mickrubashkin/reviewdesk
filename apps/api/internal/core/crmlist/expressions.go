package crmlist

import (
	"regexp"
	"strings"
)

// displayExpressionPattern matches a Bitrix24 expression in double braces:
// the display form the robot editor shows, e.g. {{Responsible person: Booking
// link}}, or a calculated one, {{=date('Y')}}.
var displayExpressionPattern = regexp.MustCompile(`\{\{[^{}]+\}\}`)

// internalExpressionPattern matches the internal form of a field, e.g.
// {=Document:ASSIGNED_BY.UF_USR_1}.
var internalExpressionPattern = regexp.MustCompile(`^\{=[A-Za-z_]+:[^{}]+\}$`)

// IsInternalExpression reports whether value is a single expression in its
// internal form.
func IsInternalExpression(value string) bool {
	return internalExpressionPattern.MatchString(value)
}

// InternalExpressions rewrites the display forms in s to their internal forms.
// "Send email" evaluates a value read from the list only in the internal form:
// the display form would go out as literal text, and only the robot editor
// turns one into the other, when a robot is saved. Calculated expressions
// ({{=...}}) are evaluated and stay as they are. internal maps a display form
// to its internal form; the display forms it lacks are returned, each once,
// and stay unchanged in the result.
func InternalExpressions(s string, internal map[string]string) (string, []string) {
	var missing []string
	seen := map[string]bool{}
	result := displayExpressionPattern.ReplaceAllStringFunc(s, func(match string) string {
		if strings.HasPrefix(strings.TrimSpace(match[2:]), "=") {
			return match
		}
		if form, ok := internal[match]; ok && form != "" {
			return form
		}
		if !seen[match] {
			seen[match] = true
			missing = append(missing, match)
		}
		return match
	})
	return result, missing
}
