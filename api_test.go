// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"bytes"
	"encoding"
	"encoding/json"
	"errors"
	"fmt"
	"testing"
)

// ExampleParseRulesLines shows default ignore and inverted allow-list actions.
func ExampleParseRulesLines() {
	ignoreRules, err := ParseRulesLines([]string{"*.tmp", "!keep.tmp"}, ParseOptions{})
	if err != nil {
		fmt.Println(err)

		return
	}

	ignore, err := NewMatcher(ignoreRules, MatcherOptions{DefaultAction: ActionInclude})
	if err != nil {
		fmt.Println(err)

		return
	}

	keep, err := ignore.Included("keep.tmp", false)
	if err != nil {
		fmt.Println(err)

		return
	}

	drop, err := ignore.Included("drop.tmp", false)
	if err != nil {
		fmt.Println(err)

		return
	}

	fmt.Printf("ignore: keep=%t drop=%t\n", keep, drop)

	allowRules, err := ParseRulesLines([]string{"*.md"}, ParseOptions{
		PlainAction:   ActionInclude,
		NegatedAction: ActionExclude,
	})
	if err != nil {
		fmt.Println(err)

		return
	}

	allow, err := NewMatcher(allowRules, MatcherOptions{DefaultAction: ActionExclude})
	if err != nil {
		fmt.Println(err)

		return
	}

	markdown, err := allow.Included("README.md", false)
	if err != nil {
		fmt.Println(err)

		return
	}

	image, err := allow.Included("image.png", false)
	if err != nil {
		fmt.Println(err)

		return
	}

	fmt.Printf("allow-list: markdown=%t image=%t\n", markdown, image)

	// Output:
	// ignore: keep=true drop=false
	// allow-list: markdown=true image=false
}

// TestActionAndRuleSourceTextAndJSON verifies canonical enum serialization.
func TestActionAndRuleSourceTextAndJSON(t *testing.T) {
	t.Parallel()

	actions := []struct {
		value Action
		token string
	}{
		{ActionUnknown, "unknown"},
		{ActionExclude, "exclude"},
		{ActionInclude, "include"},
	}
	for _, test := range actions {
		var parsed Action

		assertEnumTextAndJSON(t, test.value, test.token, &parsed)
	}

	sources := []struct {
		value RuleSource
		token string
	}{
		{SourceNone, "none"},
		{SourceMatcher, "matcher"},
		{SourceBase, "base"},
		{SourceFile, "file"},
		{SourceOverride, "override"},
	}
	for _, test := range sources {
		var parsed RuleSource

		assertEnumTextAndJSON(t, test.value, test.token, &parsed)
	}
}

// TestActionAndRuleSourceRejectInvalidValues verifies failures preserve receivers.
func TestActionAndRuleSourceRejectInvalidValues(t *testing.T) {
	t.Parallel()

	invalidAction := Action(99)
	if _, err := invalidAction.MarshalText(); !errors.Is(err, ErrInvalidRule) {
		t.Fatalf("invalid action MarshalText error=%v", err)
	}

	if _, err := json.Marshal(invalidAction); !errors.Is(err, ErrInvalidRule) {
		t.Fatalf("invalid action JSON error=%v", err)
	}

	if invalidAction.String() == "unknown" ||
		invalidAction.String() == "exclude" ||
		invalidAction.String() == "include" {
		t.Fatalf("invalid action String()=%q, want diagnostic", invalidAction.String())
	}

	action := ActionInclude
	if err := action.UnmarshalText(
		[]byte("INCLUDE"),
	); !errors.Is(err, ErrInvalidRule) || action != ActionInclude {
		t.Fatalf("invalid action text changed receiver: action=%s err=%v", action, err)
	}

	invalidSource := RuleSource(99)
	if _, err := invalidSource.MarshalText(); !errors.Is(err, ErrInvalidRule) {
		t.Fatalf("invalid source MarshalText error=%v", err)
	}

	if _, err := json.Marshal(invalidSource); !errors.Is(err, ErrInvalidRule) {
		t.Fatalf("invalid source JSON error=%v", err)
	}

	if invalidSource.String() == "none" || invalidSource.String() == "matcher" {
		t.Fatalf("invalid source String()=%q, want diagnostic", invalidSource.String())
	}

	source := SourceFile
	if err := source.UnmarshalText(
		[]byte("FILE"),
	); !errors.Is(err, ErrInvalidRule) || source != SourceFile {
		t.Fatalf("invalid source text changed receiver: source=%s err=%v", source, err)
	}
}

// TestMatchResultZeroValue verifies unknown actions are neither included nor excluded.
func TestMatchResultZeroValue(t *testing.T) {
	t.Parallel()

	var result MatchResult

	if result.Matched() || result.Included() || result.Excluded() {
		t.Fatalf(
			"zero MatchResult methods: matched=%v included=%v excluded=%v",
			result.Matched(),
			result.Included(),
			result.Excluded(),
		)
	}

	matched := MatchResult{
		RulesFile: ".rules",
		RuleIndex: 0,
		Action:    ActionInclude,
		Source:    SourceFile,
	}
	encoded, err := json.Marshal(matched)

	if err != nil || !bytes.Contains(encoded, []byte(`"rule_index":0`)) {
		t.Fatalf("Marshal(%+v) = %s, %v; want explicit rule_index 0", matched, encoded, err)
	}

	var decoded MatchResult

	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded != matched {
		t.Fatalf("Unmarshal(%s) = %+v, %v; want %+v", encoded, decoded, err, matched)
	}
}

// TestStructuredRulesKeepCompactRuleProvenance verifies skipped lines do not affect indexes.
func TestStructuredRulesKeepCompactRuleProvenance(t *testing.T) {
	t.Parallel()

	rules, err := ParseRulesLines([]string{
		"# heading",
		"",
		"/docs/**",
		"!/docs/private/**",
	}, ParseOptions{
		PlainAction:   ActionInclude,
		NegatedAction: ActionExclude,
	})
	if err != nil {
		t.Fatalf("ParseRulesLines: %v", err)
	}

	matcher := newTestMatcher(t, rules, MatcherOptions{DefaultAction: ActionExclude})
	result, err := matcher.Decide("docs/private/x.md", false)

	if err != nil ||
		result.Action != ActionExclude ||
		!result.Matched() ||
		result.RuleIndex != 1 ||
		result.Source != SourceMatcher ||
		result.RulesFile != "" {
		t.Fatalf(
			"private decision=(%+v, %v), want compact rule index 1 and standalone provenance",
			result, err,
		)
	}

	defaultResult, err := matcher.Decide("README.md", false)
	if err != nil ||
		defaultResult.Action != ActionExclude ||
		defaultResult.Source != SourceNone ||
		defaultResult.RuleIndex != -1 ||
		defaultResult.RulesFile != "" {
		t.Fatalf("default decision=(%+v, %v)", defaultResult, err)
	}
}

// TestIndependentMatchersComposition verifies separate matcher policies over shared paths.
func TestIndependentMatchersComposition(t *testing.T) {
	t.Parallel()

	type matcherPolicy struct {
		name          string
		plain         Action
		negated       Action
		defaultAction Action
		lines         []string
	}

	policies := []matcherPolicy{
		{
			name:          "ignore",
			plain:         ActionExclude,
			negated:       ActionInclude,
			defaultAction: ActionInclude,
			lines:         []string{"/docs/internal/**", "!/docs/internal/public.md"},
		},
		{
			name:          "documentation",
			plain:         ActionInclude,
			negated:       ActionExclude,
			defaultAction: ActionExclude,
			lines:         []string{"/docs/**", "!/docs/SECURITY{,.md,.txt}"},
		},
		{
			name:          "security",
			plain:         ActionInclude,
			negated:       ActionExclude,
			defaultAction: ActionExclude,
			lines:         []string{"/docs/SECURITY{,.md,.txt}"},
		},
		{
			name:          "en",
			plain:         ActionInclude,
			negated:       ActionExclude,
			defaultAction: ActionExclude,
			lines:         []string{"/docs/en/**"},
		},
	}

	compile := func(policy matcherPolicy, caseInsensitive bool) *Matcher {
		t.Helper()

		rules, err := ParseRulesLines(policy.lines, ParseOptions{
			PlainAction:   policy.plain,
			NegatedAction: policy.negated,
		})
		if err != nil {
			t.Fatalf("ParseRulesLines(%s): %v", policy.name, err)
		}

		matcher, err := NewMatcher(rules, MatcherOptions{
			DefaultAction:        policy.defaultAction,
			CaseInsensitive:      caseInsensitive,
			EnableBraceExpansion: true,
		})
		if err != nil {
			t.Fatalf("NewMatcher(%s): %v", policy.name, err)
		}

		return matcher
	}

	matchers := make([]*Matcher, len(policies))
	for i := range policies {
		matchers[i] = compile(policies[i], false)
	}

	checks := []struct {
		path    string
		permits bool
		include [4]bool
	}{
		{"docs/README.md", true, [4]bool{true, true, false, false}},
		{"docs/internal/secret.md", false, [4]bool{false, true, false, false}},
		{"docs/internal/public.md", true, [4]bool{true, true, false, false}},
		{"docs/SECURITY.md", true, [4]bool{true, false, true, false}},
		{"docs/en/guide.md", true, [4]bool{true, true, false, true}},
		{"README.md", true, [4]bool{true, false, false, false}},
	}
	for _, check := range checks {
		for i := range matchers {
			result, err := matchers[i].Decide(check.path, false)
			if err != nil || result.Included() != check.include[i] {
				t.Errorf(
					"%s.Decide(%q)=(%+v, %v), want included=%v",
					policies[i].name, check.path, result, err, check.include[i],
				)
			}
		}

		ignored, err := matchers[0].Decide(check.path, false)
		if err != nil || ignored.Included() != check.permits {
			t.Errorf(
				"ignore permits %q: result=%+v err=%v want %v",
				check.path, ignored, err, check.permits,
			)
		}
	}

	caseInsensitive := make([]*Matcher, len(policies))
	for i := range policies {
		caseInsensitive[i] = compile(policies[i], true)
	}

	for _, path := range []string{"docs/SECURITY.md", "docs/security.MD"} {
		for i := range caseInsensitive {
			upper, errUpper := caseInsensitive[i].Decide("docs/SECURITY.md", false)
			candidate, errCandidate := caseInsensitive[i].Decide(path, false)

			if errUpper != nil ||
				errCandidate != nil ||
				upper.Action != candidate.Action ||
				upper.RuleIndex != candidate.RuleIndex {
				t.Errorf(
					"case-insensitive %s decision differs for %q: upper=%+v candidate=%+v errors=(%v, %v)",
					policies[i].name, path, upper, candidate, errUpper, errCandidate,
				)
			}
		}
	}

	caseSensitiveDocumentation, _ := matchers[1].Decide("docs/security.MD", false)
	caseSensitiveSecurity, _ := matchers[2].Decide("docs/security.MD", false)

	if !caseSensitiveDocumentation.Included() || caseSensitiveSecurity.Included() {
		t.Fatalf(
			"case-sensitive lowercased SECURITY policies: documentation=%+v security=%+v",
			caseSensitiveDocumentation, caseSensitiveSecurity,
		)
	}

	overlappingA := newTestMatcher(
		t,
		[]Rule{{Action: ActionInclude, Pattern: "/docs/**"}},
		MatcherOptions{DefaultAction: ActionExclude},
	)
	overlappingB := newTestMatcher(
		t,
		[]Rule{{Action: ActionInclude, Pattern: "/docs/**"}},
		MatcherOptions{DefaultAction: ActionExclude},
	)

	for _, matcher := range []*Matcher{overlappingA, overlappingB} {
		result, err := matcher.Decide("docs/overlap.md", false)
		if err != nil || !result.Included() {
			t.Fatalf("independent overlapping allow-list result=%+v err=%v", result, err)
		}
	}
}

// assertEnumTextAndJSON verifies standard text and JSON round-trips for enum values.
func assertEnumTextAndJSON(
	t *testing.T,
	value fmt.Stringer,
	token string,
	target encoding.TextUnmarshaler,
) {
	t.Helper()

	marshaler := value.(encoding.TextMarshaler)
	text, err := marshaler.MarshalText()

	if err != nil || string(text) != token || value.String() != token {
		t.Fatalf("text=(%q, %v), String=%q; want token %q", text, err, value.String(), token)
	}

	if err := target.UnmarshalText(text); err != nil {
		t.Fatalf("UnmarshalText(%q): %v", text, err)
	}

	encoded, err := json.Marshal(value)
	if err != nil || string(encoded) != `"`+token+`"` {
		t.Fatalf("json.Marshal(%s)=(%s, %v)", token, encoded, err)
	}

	if err := json.Unmarshal(encoded, target); err != nil {
		t.Fatalf("json.Unmarshal(%s): %v", encoded, err)
	}

	parsedJSON, err := json.Marshal(target)
	if err != nil || !bytes.Equal(parsedJSON, encoded) {
		t.Fatalf("round-trip JSON=(%s, %v), want %s", parsedJSON, err, encoded)
	}
}
