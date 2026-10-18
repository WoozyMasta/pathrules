// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"strings"
	"testing"
)

// TestQuotePatternEscapesLiteralVirtualPaths verifies direct pattern quoting.
func TestQuotePatternEscapesLiteralVirtualPaths(t *testing.T) {
	t.Parallel()

	tests := []struct {
		path    string
		pattern string
	}{
		{"dir/file[1].txt", `dir/file\[1\].txt`},
		{"file*.txt", `file\*.txt`},
		{"file?.txt", `file\?.txt`},
		{"{one,two},.txt", `\{one\,two\}\,.txt`},
		{`file\name.txt`, `file\\name.txt`},
		{"é/ spaced ", "é/ spaced "},
	}
	for _, test := range tests {
		t.Run(test.path, func(t *testing.T) {
			t.Parallel()

			pattern, err := QuotePattern(test.path)
			if err != nil || pattern != test.pattern {
				t.Fatalf(
					"QuotePattern(%q)=(%q, %v), want (%q, nil)",
					test.path, pattern, err, test.pattern,
				)
			}

			for _, expandBraces := range []bool{false, true} {
				matcher := newTestMatcher(
					t,
					[]Rule{{
						Action:  ActionInclude,
						Pattern: "/" + pattern,
					}},
					MatcherOptions{
						DefaultAction:        ActionExclude,
						EnableBraceExpansion: expandBraces,
					},
				)
				assertMatch(t, matcher, test.path, false, true)
				assertMatch(t, matcher, "nested/"+test.path, false, false)
			}
		})
	}
}

// TestQuotePatternRejectsInvalidPaths verifies path validation and output limits.
func TestQuotePatternRejectsInvalidPaths(t *testing.T) {
	t.Parallel()

	for _, input := range []string{
		"", ".", "..", "a//b", "a/../b", "a\x00b", string([]byte{0xff}),
	} {
		if _, err := QuotePattern(input); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("QuotePattern(%q) error=%v, want ErrInvalidPath", input, err)
		}
	}

	if quoted, err := QuotePattern(
		strings.Repeat("a", maxPatternBytes),
	); err != nil || len(quoted) != maxPatternBytes {
		t.Fatalf("exact quoted pattern limit: length=%d err=%v", len(quoted), err)
	}

	for _, input := range []string{
		strings.Repeat("a", maxPatternBytes+1),
		strings.Repeat("*", maxPatternBytes/2+1),
	} {
		if _, err := QuotePattern(input); !errors.Is(err, ErrLimitExceeded) {
			t.Errorf("oversized quoted pattern error=%v, want ErrLimitExceeded", err)
		}
	}
}

// TestExtensionRulesPreservesActionsCaseAndLiteralSuffixes verifies suffix handling.
func TestExtensionRulesPreservesActionsCaseAndLiteralSuffixes(t *testing.T) {
	t.Parallel()

	extensions := []string{
		" rvmat ",
		".PAA",
		"*.OGG",
		"tar.gz",
		"..cfg",
		"file*.txt",
		"[x].md",
		"a,b",
		"doc{v1,v2}.txt",
		`a\b`,
		"é space",
		"",
		"   ",
	}
	want := []Rule{
		{Action: ActionExclude, Pattern: "*.rvmat"},
		{Action: ActionExclude, Pattern: "*.PAA"},
		{Action: ActionExclude, Pattern: "*.OGG"},
		{Action: ActionExclude, Pattern: "*.tar.gz"},
		{Action: ActionExclude, Pattern: "*..cfg"},
		{Action: ActionExclude, Pattern: `*.file\*.txt`},
		{Action: ActionExclude, Pattern: `*.\[x\].md`},
		{Action: ActionExclude, Pattern: `*.a\,b`},
		{Action: ActionExclude, Pattern: `*.doc\{v1\,v2\}.txt`},
		{Action: ActionExclude, Pattern: `*.a\\b`},
		{Action: ActionExclude, Pattern: "*.é space"},
	}

	rules, err := ExtensionRules(extensions, ActionExclude)
	if err != nil || len(rules) != len(want) {
		t.Fatalf("ExtensionRules() returned %d rules, err=%v; want %d", len(rules), err, len(want))
	}

	for i := range want {
		if rules[i] != want[i] {
			t.Fatalf("rule[%d]=%+v, want %+v", i, rules[i], want[i])
		}
	}

	matcher := newTestMatcher(t, rules, MatcherOptions{DefaultAction: ActionInclude})
	for _, candidate := range []string{
		"asset.rvmat", "asset.PAA", "asset.OGG", "asset.tar.gz", "asset..cfg", "asset.file*.txt",
		"asset.[x].md", "asset.a,b", "asset.doc{v1,v2}.txt", `asset.a\b`, "asset.é space",
	} {
		result := assertMatch(t, matcher, candidate, false, true)
		if !result.Excluded() {
			t.Errorf("%q action=%s, want exclude", candidate, result.Action)
		}
	}

	assertMatch(t, matcher, "asset.paa", false, false)

	included, err := ExtensionRules([]string{"PAA"}, ActionInclude)
	if err != nil || len(included) != 1 || included[0].Action != ActionInclude {
		t.Fatalf("include ExtensionRules()=(%+v, %v)", included, err)
	}

	includedMatcher := newTestMatcher(t, included, MatcherOptions{DefaultAction: ActionExclude})
	assertMatch(t, includedMatcher, "asset.PAA", false, true)
	assertMatch(t, includedMatcher, "asset.paa", false, false)

	foldedMatcher := newTestMatcher(
		t, included,
		MatcherOptions{
			DefaultAction:   ActionExclude,
			CaseInsensitive: true,
		},
	)
	assertMatch(t, foldedMatcher, "asset.paa", false, true)
}

// TestExtensionRulesRejectsInvalidInputs verifies errors never return partial rules.
func TestExtensionRulesRejectsInvalidInputs(t *testing.T) {
	t.Parallel()

	for _, input := range []string{".", "..", ".", "*.", "a/b", string([]byte{0xff}), "a\x00b"} {
		rules, err := ExtensionRules([]string{input}, ActionInclude)
		if !errors.Is(err, ErrInvalidRule) || len(rules) != 0 {
			t.Errorf(
				"ExtensionRules(%q)=(%+v, %v), want no rules and ErrInvalidRule",
				input, rules, err,
			)
		}
	}

	if rules, err := ExtensionRules(
		nil, ActionUnknown,
	); !errors.Is(err, ErrInvalidRule) || len(rules) != 0 {
		t.Fatalf(
			"invalid action ExtensionRules()=(%+v, %v), want no rules and ErrInvalidRule",
			rules, err,
		)
	}

	if rules, err := ExtensionRules(nil, ActionInclude); err != nil || len(rules) != 0 {
		t.Fatalf("empty ExtensionRules()=(%+v, %v)", rules, err)
	}

	if rules, err := ExtensionRules(
		[]string{"txt", "bad/suffix"},
		ActionInclude,
	); !errors.Is(err, ErrInvalidRule) || len(rules) != 0 {
		t.Fatalf(
			"partial ExtensionRules()=(%+v, %v), want no rules and ErrInvalidRule",
			rules, err,
		)
	}

	exactSuffix := strings.Repeat("x", maxPatternBytes-2)
	if rules, err := ExtensionRules([]string{exactSuffix}, ActionInclude); err != nil ||
		len(rules) != 1 ||
		len(rules[0].Pattern) != maxPatternBytes {
		t.Fatalf("exact extension pattern limit: rules=%d err=%v", len(rules), err)
	}

	if rules, err := ExtensionRules(
		[]string{exactSuffix + "x"},
		ActionInclude,
	); !errors.Is(err, ErrLimitExceeded) || len(rules) != 0 {
		t.Fatalf("over extension pattern limit: rules=%d err=%v", len(rules), err)
	}

	tooMany := make([]string, maxRules, maxRules+1)
	for i := range tooMany {
		tooMany[i] = "txt"
	}

	if rules, err := ExtensionRules(
		tooMany, ActionInclude,
	); err != nil || len(rules) != maxRules {
		t.Fatalf("exact rule limit: rules=%d err=%v", len(rules), err)
	}

	tooMany = append(tooMany, "txt")
	if rules, err := ExtensionRules(
		tooMany, ActionInclude,
	); !errors.Is(err, ErrLimitExceeded) || len(rules) != 0 {
		t.Fatalf("over-limit ExtensionRules() returned %d rules, err=%v", len(rules), err)
	}
}
