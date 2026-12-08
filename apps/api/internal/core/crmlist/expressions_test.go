package crmlist

import (
	"slices"
	"testing"
)

func TestInternalExpressions(t *testing.T) {
	internal := map[string]string{
		"{{Responsible person: Booking link}}": "{=Document:ASSIGNED_BY.UF_USR_1}",
		"{{Responsible person: Phone}}":        "",
	}
	input := `<a href="{{Responsible person: Booking link}}">Book</a> {{Responsible person: Booking link}}` +
		` © {{=date('Y')}} {=Document:ASSIGNED_BY_PRINTABLE} {{Contact: Name}} {{Responsible person: Phone}} {{Contact: Name}}`

	got, missing := InternalExpressions(input, internal)

	want := `<a href="{=Document:ASSIGNED_BY.UF_USR_1}">Book</a> {=Document:ASSIGNED_BY.UF_USR_1}` +
		` © {{=date('Y')}} {=Document:ASSIGNED_BY_PRINTABLE} {{Contact: Name}} {{Responsible person: Phone}} {{Contact: Name}}`
	if got != want {
		t.Fatalf("unexpected result:\n%s", got)
	}
	if !slices.Equal(missing, []string{"{{Contact: Name}}", "{{Responsible person: Phone}}"}) {
		t.Fatalf("unexpected missing forms: %q", missing)
	}
}

func TestIsInternalExpression(t *testing.T) {
	for value, want := range map[string]bool{
		"{=Document:ASSIGNED_BY.UF_USR_1}":      true,
		"{=Document:ASSIGNED_BY_PRINTABLE}":     true,
		"{{Responsible person: Booking link}}": false,
		"{=Document:A} {=Document:B}":          false,
		"":                                     false,
	} {
		if got := IsInternalExpression(value); got != want {
			t.Errorf("IsInternalExpression(%q) = %v, want %v", value, got, want)
		}
	}
}
