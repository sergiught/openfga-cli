package tui

import (
	"strings"
	"testing"

	lipgloss "charm.land/lipgloss/v2"
)

func TestValidatorsCheckShapeAndStayQuietOnEmpty(t *testing.T) {
	tests := []struct {
		name string
		fn   func(string) error
		in   string
		bad  bool
	}{
		{"object empty", vObjectRef, "", false},
		{"object templated id", vObjectRef, "organization:{{ input.data.id }}", false},
		{"object templated type", vObjectRef, "{{ input.type }}:{{ input.id }}", false},
		{"object colon inside template", vObjectRef, `org:{{ x == "a:b" ? y : z }}`, false},
		{"object missing id", vObjectRef, "organization", true},
		{"object empty type", vObjectRef, ":{{ input.id }}", true},
		{"object wildcard", vObjectRef, "user:*", true},
		{"object userset", vObjectRef, "team:eng#member", true},

		{"user wildcard", vUserRef, "user:*", false},
		{"user userset", vUserRef, "team:eng#member", false},
		{"user missing id", vUserRef, "user", true},
		{"object templated whole", vObjectRef, "{{ input.object }}", false},
		{"user templated whole", vUserRef, " {{ input.user }} ", false},
		{"user literal T", vUserRef, "T", true},
		{"user two templates", vUserRef, "{{ a }}{{ b }}", true},
		{"object whole template unclosed", vObjectRef, "{{ input.object", true},

		{"unclosed template", vTemplate, "user:{{ input.id", true},
		{"stray close", vTemplate, "user: input.id }}", true},
		{"balanced", vTemplate, "{{ a }}-{{ b }}", false},

		{"ident ok", vIdent, "identity", false},
		{"ident underscore", vIdent, "_org2", false},
		{"ident leading digit", vIdent, "2org", true},
		{"ident dotted", vIdent, "org.id", true},
		{"ident spaced", vIdent, "my org", true},

		{"context pair", vContextPairs, "region={{ input.r }}", false},
		{"context comma in template", vContextPairs, "r={{ f(a,b) }}, s={{ c }}", false},
		{"context missing value", vContextPairs, "region=", true},
		{"context missing equals", vContextPairs, "region", true},
		// The commit cuts each pair on its first raw =, so the validator does
		// too: this one would commit the key "{{ a".
		{"context equals inside a templated key", vContextPairs, "{{ a == b }}k=v", true},
		{"context two pairs", vContextPairs, "a=1,b={{ y }}", false},
		{"context equals inside the value", vContextPairs, "ok={{ a == b }}", false},
		{"context key not an identifier", vContextPairs, "my key=1", true},

		{"filter object empty", vFilterObject, "", false},
		{"filter object type prefix", vFilterObject, "organization:", false},
		{"filter object full", vFilterObject, "organization:org_1", false},
		{"filter object templated id", vFilterObject, "organization:{{ input.data.object.id }}", false},
		{"filter object bare type", vFilterObject, "organization", true},
		{"filter object templated whole", vFilterObject, "{{ input.obj }}", false},
		// stripTemplates marks a template with "T", so a literal run of T's must
		// not be mistaken for one: it is as colonless as "organization".
		{"filter object literal T", vFilterObject, "T", true},
		{"filter object literal TTT", vFilterObject, "TTT", true},
		{"filter object literal T then template", vFilterObject, "T{{ x }}", true},
		{"filter object two templates no colon", vFilterObject, "{{ a }}{{ b }}", true},
		{"filter object two templates with colon", vFilterObject, "{{ a }}:{{ b }}", false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.fn(tc.in)
			if tc.bad && err == nil {
				t.Fatalf("%q should have been rejected", tc.in)
			}
			if !tc.bad && err != nil {
				t.Fatalf("%q rejected: %v", tc.in, err)
			}
		})
	}
}

// A blank filter object is a mapper validation error, not a wildcard, so the
// form must say so before the document is compiled.
func TestBlankFilterObjectIsFlaggedOnSubmit(t *testing.T) {
	if err := vFilterObject("organization"); err == nil {
		t.Fatal("a bare type with no colon should be rejected")
	} else if !strings.Contains(err.Error(), "a type like organization:") {
		t.Fatalf("message should name the type prefix, got %q", err)
	}
}

// An expected tuple's fields are the values FGA stores: no template, and a
// context in key=value pairs.
func TestExpectationValidatorsTakeLiteralsOnly(t *testing.T) {
	for name, tc := range map[string]struct {
		fn   func(string) error
		in   string
		want string
	}{
		"object template":  {vLiteral(vObjectRef), "organization:{{ input.id }}", "must be literal, not a template"},
		"user template":    {vLiteral(vUserRef), "{{ input.user }}", "must be literal, not a template"},
		"context template": {vExpectedContext, "region={{ input.r }}", "must be literal, not a template"},
		"context no value": {vExpectedContext, "region", "need key=value, key=value"},
		"object shape":     {vLiteral(vObjectRef), "organization", "must be type:id"},
		"required":         {vRequiredTuplePart(vLiteral(nil)), " ", "required"},
	} {
		if err := tc.fn(tc.in); err == nil || err.Error() != tc.want {
			t.Errorf("%s: %q gave %v, want %q", name, tc.in, err, tc.want)
		}
	}
	for _, ok := range []string{"", "region=eu", "region=eu, tier=gold"} {
		if err := vExpectedContext(ok); err != nil {
			t.Errorf("%q rejected: %v", ok, err)
		}
	}
}

// Overlay forms get the dialog's content width, 34 cells at an 80-column
// terminal, and an error row carries a 2-cell indent, so a message has to fit
// in 32 cells or the form cuts off what the user has to do.
func TestValidatorMessagesFitAnEightyColumnDialog(t *testing.T) {
	const budget = 32
	for name, tc := range map[string]struct {
		check func(string) error
		in    string
	}{
		"template unclosed":    {vTemplate, "user:{{ input.id"},
		"template stray close": {vTemplate, "user:}}"},
		"object shape":         {vObjectRef, "organization"},
		"object wildcard":      {vObjectRef, "user:*"},
		"user shape":           {vUserRef, "user"},
		"filter object":        {vFilterObject, "organization"},
		"ident":                {vIdent, "1a"},
		"context pairs":        {vContextPairs, "region"},
		"context key":          {vContextPairs, "1a=x"},
		"expected context":     {vExpectedContext, "region"},
		"expected context key": {vExpectedContext, "1a=x"},
		"expected template":    {vLiteral(vObjectRef), "organization:{{ input.id }}"},
		"required expected":    {vRequiredTuplePart(nil), ""},
	} {
		err := tc.check(tc.in)
		if err == nil {
			t.Errorf("%s: %q should be refused", name, tc.in)
			continue
		}
		if w := lipgloss.Width(err.Error()); w > budget {
			t.Errorf("%s: message is %d cells, want at most %d: %q", name, w, budget, err)
		}
	}
}

// vIdent names the rule that was broken, plain and inside a context pair.
func TestIdentMessagesNameTheRule(t *testing.T) {
	for _, tc := range []struct {
		check    func(string) error
		in, want string
	}{
		{vIdent, "1a", "can't start with a digit"},
		{vIdent, "a b", "letters, digits and _ only"},
		{vIdent, "a.b", "letters, digits and _ only"},
		{vContextPairs, "1a=x", "key: can't start with a digit"},
		{vContextPairs, "a.b=x", "key: letters, digits and _ only"},
	} {
		if err := tc.check(tc.in); err == nil || err.Error() != tc.want {
			t.Errorf("%q: got %v, want %q", tc.in, err, tc.want)
		}
	}
}
