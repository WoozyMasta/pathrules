// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"regexp"
	"strings"
	"testing"
)

// TestMatcherPathAndDirectorySemantics verifies anchoring and directory inheritance.
func TestMatcherPathAndDirectorySemantics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		path    string
		isDir   bool
		matched bool
		fold    bool
	}{
		{pattern: "foo", path: "x/foo", isDir: false, matched: true},
		{pattern: "foo", path: "x\ny/foo", isDir: false, matched: true},
		{pattern: "foo", path: "foo/bar", isDir: false, matched: false},
		{pattern: "/foo", path: "foo", isDir: false, matched: true},
		{pattern: "/foo", path: "x/foo", isDir: false, matched: false},
		{pattern: "foo/bar", path: "foo/bar", isDir: false, matched: true},
		{pattern: "foo/bar", path: "x/foo/bar", isDir: false, matched: false},
		{pattern: "**/foo/bar", path: "foo/bar", isDir: false, matched: true},
		{pattern: "**/foo/bar", path: "x/foo/bar", isDir: false, matched: true},
		{pattern: "/build/", path: "build", isDir: false, matched: false},
		{pattern: "/build/", path: "build", isDir: true, matched: true},
		{pattern: "/build/", path: "build/file", isDir: false, matched: true},
		{pattern: "build/", path: "build", isDir: false, matched: false},
		{pattern: "foo/", path: "foobar/file", isDir: false, matched: false},
		{pattern: "foo/", path: "x/foo/y", isDir: false, matched: true},
		{pattern: "foo/", path: "x/foo", isDir: false, matched: false},
		{pattern: "a/b*/", path: "a/b", isDir: false, matched: false},
		{pattern: "a/b*/", path: "a/b/file", isDir: false, matched: true},
		{pattern: "a/[b]/", path: "a/b", isDir: false, matched: false},
		{pattern: "a/[b]/", path: "a/b/file", isDir: false, matched: true},
		{pattern: "[a-z]é?/", path: "Aé\n", matched: false, fold: true},
		{pattern: "[a-z]é?/", path: "Aé\n", isDir: true, matched: true, fold: true},
		{pattern: "[a-z]é?/", path: "x\ny/Aé界/file", matched: true, fold: true},
		{pattern: "[a-z]é?/", path: "x/AÉ界/file", matched: false, fold: true},
		{pattern: "[a-z]é?/", path: "x/Aé界-extra/file", matched: false, fold: true},
		{pattern: "/[a-z]é?/", path: "x/Aé界/file", matched: false, fold: true},
		{pattern: "[a-z]é?/", path: "x/Aé界", matched: false, fold: true},
		{pattern: "root/[a]/*/", path: "root/a/file", matched: false},
		{pattern: "root/[a]/*/", path: "root/a/sub/file", matched: true},
		{pattern: `/Docs\*/É/[a]`, path: "dOCS*/É/a", matched: true, fold: true},
		{pattern: `/Docs\*/É/[a]`, path: "docs*/é/a", matched: false, fold: true},
		{pattern: "root/tools/[a]", path: "root/tools-extra/a", matched: false},
		{pattern: "root/tools/[a]", path: "nested/root/tools/a", matched: false},
		{pattern: "/docs/**", path: "docs/a/b.md", isDir: false, matched: true},
		{pattern: "/docs/**", path: "docs", isDir: true, matched: false},
		{pattern: "/**/.DS_Store", path: ".DS_Store", isDir: false, matched: true},
		{pattern: "/**/.DS_Store", path: "docs/.DS_Store", isDir: false, matched: true},
		{pattern: "docs/{en,ru}/**", path: "nested/docs/en/index.md", isDir: false, matched: false},
		{pattern: "**/docs/{en,ru}/**", path: "nested/docs/en/index.md", isDir: false, matched: true},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.path, func(t *testing.T) {
			t.Parallel()

			matcher := newTestMatcher(
				t,
				[]Rule{{Action: ActionExclude, Pattern: test.pattern}},
				MatcherOptions{
					EnableBraceExpansion: strings.Contains(test.pattern, "{"),
					CaseInsensitive:      test.fold,
				},
			)
			assertMatch(t, matcher, test.path, test.isDir, test.matched)
		})
	}
}

// TestMatcherDoubleStarSemantics verifies recursive wildcard component behavior.
func TestMatcherDoubleStarSemantics(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		path    string
		isDir   bool
		matched bool
	}{
		{pattern: "a/**/b", path: "a/b", isDir: false, matched: true},
		{pattern: "a/***/b", path: "a/b", isDir: false, matched: true},
		{pattern: "a/**/**/b", path: "a/b", isDir: false, matched: true},
		{pattern: "a/**/b", path: "a/x/y/b", isDir: false, matched: true},
		{pattern: "**/**/b", path: "x/b", isDir: false, matched: true},
		{pattern: "**/**/", path: "x", isDir: true, matched: true},
		{pattern: "a/**b", path: "a/x/y/b", isDir: false, matched: false},
		{pattern: "a/x**/b", path: "a/xyz/q/b", isDir: false, matched: false},
		{pattern: "a/**", path: "a", isDir: true, matched: false},
		{pattern: "a/**/**", path: "a", isDir: true, matched: false},
		{pattern: "a/**/**", path: "a/sub", isDir: false, matched: true},
		{pattern: "a/**", path: "a/file", isDir: false, matched: true},
		{pattern: "a/**/", path: "a/file", isDir: false, matched: false},
		{pattern: "a/**/", path: "a/sub", isDir: true, matched: true},
		{pattern: "a/**/", path: "a/sub/file", isDir: false, matched: true},
		{pattern: "**/", path: "file", matched: false},
		{pattern: "**/", path: "dir/file", matched: true},
		{pattern: "**", path: "x/y", isDir: false, matched: true},
		{pattern: "/**", path: "x/y", isDir: false, matched: true},
		{pattern: "a/**/b", path: "a/x\ny/b", isDir: false, matched: true},
		{pattern: "a/**/[b]/", path: "a/b/file", matched: true},
		{pattern: "a/**/[b]/", path: "a/x\ny/b/file", matched: true},
		{pattern: "a/**/[b]/", path: "a/x/b", matched: false},
		{pattern: "a/**/[b]/", path: "a/x/beta/file", matched: false},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.path, func(t *testing.T) {
			t.Parallel()

			matcher := newTestMatcher(
				t,
				[]Rule{{Action: ActionExclude, Pattern: test.pattern}},
				MatcherOptions{},
			)
			assertMatch(t, matcher, test.path, test.isDir, test.matched)
		})
	}
}

// TestMatcherEscapingAndUnicode verifies escapes and Unicode code-point matching.
func TestMatcherEscapingAndUnicode(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		path    string
		matched bool
	}{
		{pattern: `file\*.txt`, path: "file*.txt", matched: true},
		{pattern: `file\*.txt`, path: "fileA.txt", matched: false},
		{pattern: `data\[0\].bin`, path: "data[0].bin", matched: true},
		{pattern: `\[`, path: "[", matched: true},
		{pattern: `[\]]`, path: "]", matched: true},
		{pattern: `foo\/bar`, path: "foo/bar", matched: true},
		{pattern: "é[ab]", path: "éa", matched: true},
		{pattern: "?", path: "é", matched: true},
		{pattern: "??", path: "é", matched: false},
		{pattern: "a?", path: "aé", matched: true},
		{pattern: "a?", path: "a*", matched: true},
		{pattern: "a?", path: "a/x", matched: false},
		{pattern: "*?.md", path: "aé.md", matched: true},
		{pattern: "*?.md", path: "a.md", matched: true},
		{pattern: "*a", path: "*ba", matched: true},
		{pattern: "abc*abc", path: "abc", matched: false},
		{pattern: "abc*abc", path: "abcabc", matched: true},
		{pattern: "*.ext", path: "nested/file.ext", matched: true},
		{pattern: "*.ext", path: "nested/file.ext/extra", matched: false},
		{pattern: "/docs/*.md", path: "docs/readme.md", matched: true},
		{pattern: "/docs/*.md", path: "docs/sub/readme.md", matched: false},
		{pattern: `data\[0\].bin`, path: "data[0].bin", matched: true},
		{pattern: `*.\*.md`, path: "file.*.md", matched: true},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.path, func(t *testing.T) {
			t.Parallel()

			matcher := newTestMatcher(
				t,
				[]Rule{{Action: ActionExclude, Pattern: test.pattern}},
				MatcherOptions{},
			)
			assertMatch(t, matcher, test.path, false, test.matched)
		})
	}

	if _, err := NewMatcher(
		[]Rule{{Action: ActionExclude, Pattern: `dangling\`}},
		MatcherOptions{},
	); !errors.Is(err, ErrInvalidPattern) {
		t.Fatalf("dangling escape error=%v, want ErrInvalidPattern", err)
	}
}

// TestMatcherCharacterClasses verifies class syntax and separator exclusion.
func TestMatcherCharacterClasses(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		path    string
		fold    bool
		matched bool
	}{
		{pattern: "[!x]", path: "é", fold: false, matched: true},
		{pattern: "[^x]", path: "é", fold: false, matched: true},
		{pattern: "[!A]", path: "a", fold: true, matched: false},
		{pattern: "[A-z]", path: "_", fold: true, matched: true},
		{pattern: "[[:upper:]]", path: "a", fold: true, matched: true},
		{pattern: "[[:digit:]]", path: "7", fold: false, matched: true},
		{pattern: "[[:digit:]-]", path: "7", matched: true},
		{pattern: "[[:digit:]-]", path: "-", matched: true},
		{pattern: "[[:alpha:]-]", path: "A", matched: true},
		{pattern: "[[:alpha:]-]", path: "-", matched: true},
		{pattern: "[![:digit:]-]", path: "a", matched: true},
		{pattern: "[![:digit:]-]", path: "-", matched: false},
		{pattern: "[![:digit:]-]", path: "7", matched: false},
		{pattern: "[]a]", path: "]", fold: false, matched: true},
		{pattern: `[a\-z]`, path: "-", fold: false, matched: true},
		{pattern: `[a\-z]`, path: "m", fold: false, matched: false},
		{pattern: `[+-\-]`, path: "+", matched: true},
		{pattern: `[+-\-]`, path: ",", matched: true},
		{pattern: `[+-\-]`, path: "-", matched: true},
		{pattern: `[+-\-]`, path: ".", matched: false},
		{pattern: `[\--0]`, path: "-", matched: true},
		{pattern: `[\--0]`, path: ".", matched: true},
		{pattern: `[\--0]`, path: "0", matched: true},
		{pattern: `[\--0]`, path: "1", matched: false},
		{pattern: "[[]", path: "[", fold: false, matched: true},
		{pattern: "a/a[.-0]b", path: "a/a/b", fold: false, matched: false},
		{pattern: "a/a[!x]b", path: "a/a/b", fold: false, matched: false},
		{pattern: "[[:lower:]]", path: "é", fold: false, matched: false},
		{pattern: "[Ä]", path: "ä", fold: true, matched: false},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.path, func(t *testing.T) {
			t.Parallel()

			matcher := newTestMatcher(
				t,
				[]Rule{{Action: ActionExclude, Pattern: test.pattern}},
				MatcherOptions{CaseInsensitive: test.fold},
			)
			if test.path == "." {
				if got := matcher.patterns[0].matches(test.path, false); got != test.matched {
					t.Errorf("compiled class matched %q=%t, want %t", test.path, got, test.matched)
				}
			} else {
				assertMatch(t, matcher, test.path, false, test.matched)
			}
		})
	}

	for _, pattern := range []string{
		"foo[", "[z-a]", "[[:missing:]]", "[a-[[:upper:]]]", "[[:upper:]-a]",
		"[]", "[a/b]", "a//b", "//a", "a//", "/a//", `\/\/a`, `a\/\/`,
		"[[::]]", "/", "a/.", "a/..", `a/\.`, `a/\.\./b`,
		string([]byte{'x', 0xff}),
		strings.Repeat("[", 4096),
	} {
		if _, err := NewMatcher(
			[]Rule{{Action: ActionExclude, Pattern: pattern}},
			MatcherOptions{},
		); !errors.Is(
			err,
			ErrInvalidPattern,
		) {
			t.Errorf("NewMatcher(%q) error=%v, want ErrInvalidPattern", pattern, err)
		}
	}

	if _, err := NewMatcher(
		[]Rule{{Action: ActionExclude, Pattern: "{a/,b/}/"}},
		MatcherOptions{EnableBraceExpansion: true},
	); !errors.Is(err, ErrInvalidPattern) {
		t.Fatalf("expanded duplicate separators error=%v, want ErrInvalidPattern", err)
	}
}

// TestMatcherUsesSpecializedPatterns verifies literals and simple suffix globs avoid RE2.
func TestMatcherUsesSpecializedPatterns(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		kind    patternKind
	}{
		{pattern: "README.md", kind: patternLiteral},
		{pattern: `data\[0\].bin`, kind: patternLiteral},
		{pattern: "*.md", kind: patternSimpleStar},
		{pattern: "?", kind: patternSimpleQuestion},
		{pattern: "readme?.md", kind: patternSimpleQuestion},
		{pattern: "*?.md", kind: patternSimpleQuestion},
		{pattern: "/docs/*.md", kind: patternSimpleStar},
		{pattern: "docs/archive/*.tar.gz", kind: patternSimpleStar},
	}
	for _, test := range tests {
		matcher := newTestMatcher(
			t,
			[]Rule{{Action: ActionExclude, Pattern: test.pattern}},
			MatcherOptions{},
		)
		if got := matcher.patterns[0]; got.kind != test.kind || got.re != nil {
			t.Errorf("pattern %q compiled as %+v, want kind %d without regexp", test.pattern, got, test.kind)
		}
	}
}

// TestMatcherMixedStrategiesPreserveWinner verifies strategy-independent ordering and provenance.
func TestMatcherMixedStrategiesPreserveWinner(t *testing.T) {
	t.Parallel()

	matcher := newTestMatcher(t, []Rule{
		{Action: ActionExclude, Pattern: "README.md"},
		{Action: ActionInclude, Pattern: "*.md"},
		{Action: ActionExclude, Pattern: "/docs/**"},
		{Action: ActionInclude, Pattern: "docs/README.md"},
	}, MatcherOptions{})

	if result := assertMatch(t, matcher, "docs/README.md", false, true); result.RuleIndex != 3 {
		t.Fatalf("mixed-strategy winner=%+v, want rule index 3", result)
	}

	if result := assertMatch(t, matcher, "docs/private/file.md", false, true); result.RuleIndex != 2 {
		t.Fatalf("fallback winner=%+v, want rule index 2", result)
	}
}

// TestMatcherSpecializedStrategiesAgreeWithRegexp checks dispatch against an RE2 reference.
func TestMatcherSpecializedStrategiesAgreeWithRegexp(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		path    string
		isDir   bool
		fold    bool
	}{
		{pattern: "literal.txt", path: "nested/literal.txt"},
		{pattern: `literal\*.txt`, path: "nested/literal*.txt"},
		{pattern: "*.md", path: "nested/a*b.md"},
		{pattern: "/docs/*.md", path: "docs/sub/readme.md"},
		{pattern: "/docs/*.md", path: "docs/readme.md"},
		{pattern: "readme?.md", path: "nested/readmeé.md"},
		{pattern: "*?.md", path: "nested/aé.md"},
		{pattern: "*?.md", path: "nested/é.md"},
		{pattern: "nested/readme?.md", path: "nested/readmeX.md\n"},
		{pattern: "docs/", path: "docs/sub/file.md"},
		{pattern: "build*/", path: "x/build-cache/out.bin"},
		{pattern: "README.md", path: "README.MD", fold: true},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.path, func(t *testing.T) {
			t.Parallel()

			matcher := newTestMatcher(
				t,
				[]Rule{{Action: ActionExclude, Pattern: test.pattern}},
				MatcherOptions{CaseInsensitive: test.fold},
			)
			candidate := test.path

			if test.fold {
				candidate = asciiLower(candidate)
			}

			got := matcher.patterns[0].matches(candidate, test.isDir)
			want := regexpReferenceMatch(matcher.patterns[0], candidate, test.isDir)

			if got != want {
				t.Errorf("specialized match=%t, regexp reference=%t", got, want)
			}
		})
	}
}

// TestMatcherBraceAlternativesOwnTheirPathFlags verifies per-alternative slash flags.
func TestMatcherBraceAlternativesOwnTheirPathFlags(t *testing.T) {
	t.Parallel()

	matcher := newTestMatcher(
		t,
		[]Rule{{Action: ActionExclude, Pattern: "{foo/,/root,bar}"}},
		MatcherOptions{EnableBraceExpansion: true},
	)
	assertMatch(t, matcher, "foo/file", false, true)
	assertMatch(t, matcher, "x/root", false, false)
	assertMatch(t, matcher, "root", false, true)
	assertMatch(t, matcher, "x/bar", false, true)
	assertMatch(t, matcher, "bar", false, true)

	if result := assertMatch(t, matcher, "root", false, true); result.RuleIndex != 0 {
		t.Fatalf("expanded rule index=%d, want original rule index 0", result.RuleIndex)
	}
}

// TestMatcherConsumerShapedBraceRules verifies representative consumer patterns.
func TestMatcherConsumerShapedBraceRules(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		path    string
		fold    bool
		matched bool
	}{
		{
			pattern: "/{LICENSE,LICENCE}{,.md,.markdown,.txt}",
			path:    "LICENCE.markdown",
			fold:    false,
			matched: true,
		},
		{
			pattern: "/{LICENSE,LICENCE}{,.md,.markdown,.txt}",
			path:    "nested/LICENSE.md",
			fold:    false,
			matched: false,
		},
		{
			pattern: "/THIRD[-_]PARTY[-_]NOTICES{,.md,.txt}",
			path:    "THIRD_PARTY-NOTICES.txt",
			fold:    false,
			matched: true,
		},
		{
			pattern: "/THIRD[-_]PARTY[-_]NOTICES{,.md,.txt}",
			path:    "THIRD/PARTY-NOTICES.txt",
			fold:    false,
			matched: false,
		},
		{
			pattern: "/{.github,.gitlab}/SECURITY{,.md,.markdown,.txt}",
			path:    ".github/SECURITY.md",
			fold:    false,
			matched: true,
		},
		{
			pattern: "/{.github,.gitlab}/SECURITY{,.md,.markdown,.txt}",
			path:    ".gitlab/SECURITY.txt",
			fold:    false,
			matched: true,
		},
		{
			pattern: "/{.github,.gitlab}/SECURITY{,.md,.markdown,.txt}",
			path:    "nested/.github/SECURITY.md",
			fold:    false,
			matched: false,
		},
		{
			pattern: "/README{,.md,.markdown,.mdown,.txt}",
			path:    "Readme.MD",
			fold:    false,
			matched: false,
		},
		{
			pattern: "/README{,.md,.markdown,.mdown,.txt}",
			path:    "Readme.MD",
			fold:    true,
			matched: true,
		},
	}
	for _, test := range tests {
		t.Run(test.pattern+"/"+test.path, func(t *testing.T) {
			t.Parallel()

			matcher := newTestMatcher(
				t,
				[]Rule{{
					Action:  ActionInclude,
					Pattern: test.pattern,
				}},
				MatcherOptions{
					DefaultAction:        ActionExclude,
					CaseInsensitive:      test.fold,
					EnableBraceExpansion: true,
				})
			assertMatch(t, matcher, test.path, false, test.matched)
		})
	}
}

// TestMatcherCaseInsensitiveRangesAndBraceExpansion verifies option interactions.
func TestMatcherCaseInsensitiveRangesAndBraceExpansion(t *testing.T) {
	t.Parallel()

	matcher := newTestMatcher(
		t,
		[]Rule{{
			Action:  ActionExclude,
			Pattern: "{[A-z],FILE.MD,FILE.TXT}",
		}},
		MatcherOptions{
			CaseInsensitive:      true,
			EnableBraceExpansion: true,
		},
	)
	assertMatch(t, matcher, "_", false, true)
	assertMatch(t, matcher, "file.txt", false, true)
	assertMatch(t, matcher, "Ä", false, false)
}

// TestMatcherRejectsInvalidPathsAndOptions verifies public boundary validation.
func TestMatcherRejectsInvalidPathsAndOptions(t *testing.T) {
	t.Parallel()

	matcher := newTestMatcher(t, nil, MatcherOptions{})
	for _, candidate := range []string{
		"", ".", "..", "/a", "a/", "./a", "a//b", "a/../b", "a/.", "a\x00b", string([]byte{0xff}),
	} {
		if result, err := matcher.Decide(
			candidate,
			false,
		); !errors.Is(err, ErrInvalidPath) ||
			result != (MatchResult{}) {
			t.Errorf("Decide(%q) error=%v, want ErrInvalidPath", candidate, err)
		}
	}

	if included, err := matcher.Included("", false); included ||
		!errors.Is(err, ErrInvalidPath) {
		t.Errorf("Included(empty)=(%v, %v), want false and ErrInvalidPath", included, err)
	}

	valid := newTestMatcher(
		t, []Rule{{Action: ActionExclude, Pattern: `a\\b`}}, MatcherOptions{},
	)
	assertMatch(t, valid, `a\b`, false, true)
	assertMatch(t, valid, "C:/foo", false, false)

	if _, err := NewMatcher(
		nil,
		MatcherOptions{DefaultAction: Action(99)},
	); !errors.Is(err, ErrInvalidMatcherOptions) {
		t.Fatalf("invalid default action error=%v, want ErrInvalidMatcherOptions", err)
	}

	if _, err := NewMatcher(
		[]Rule{{Pattern: "x", Action: ActionUnknown}},
		MatcherOptions{},
	); !errors.Is(
		err,
		ErrInvalidRule,
	) {
		t.Fatalf("unknown rule action error=%v, want ErrInvalidRule", err)
	}

	if _, err := NewMatcher(nil, MatcherOptions{}); err != nil {
		t.Fatalf("empty matcher: %v", err)
	}
}

// TestMatcherPreservesPatternWhitespace verifies direct and parsed whitespace behavior.
func TestMatcherPreservesPatternWhitespace(t *testing.T) {
	t.Parallel()

	matcher := newTestMatcher(
		t, []Rule{{Action: ActionExclude, Pattern: "foo "}}, MatcherOptions{},
	)
	assertMatch(t, matcher, "foo ", false, true)
	assertMatch(t, matcher, "foo", false, false)

	parsed, err := ParseRulesString("foo ", ParseOptions{})
	if err != nil || len(parsed) != 1 || parsed[0].Pattern != "foo" {
		t.Fatalf("default parsed rules=%+v err=%v", parsed, err)
	}

	parsed, err = ParseRulesString("foo\\ ", ParseOptions{})
	if err != nil || len(parsed) != 1 || parsed[0].Pattern != `foo\ ` {
		t.Fatalf("escaped-space rules=%+v err=%v", parsed, err)
	}
}

// TestMatcherLiteralRuleIndexAndLongInputs verifies rule indices and long paths.
func TestMatcherLiteralRuleIndexAndLongInputs(t *testing.T) {
	t.Parallel()

	rules := []Rule{
		{Action: ActionExclude, Pattern: "*.tmp"},
		{Action: ActionInclude, Pattern: "*.tmp"},
		{Action: ActionExclude, Pattern: "keep.tmp"},
	}
	matcher := newTestMatcher(t, rules, MatcherOptions{DefaultAction: ActionExclude})
	result := assertMatch(t, matcher, "keep.tmp", false, true)

	if result.RuleIndex != 2 ||
		result.Included() ||
		result.Source != SourceMatcher ||
		result.RulesFile != "" {
		t.Fatalf("decision=%+v, want last matching rule index 2 and exclude", result)
	}

	result = assertMatch(t, matcher, "other.tmp", false, true)
	if result.RuleIndex != 1 || !result.Included() {
		t.Fatalf("decision=%+v, want rule index 1 and include", result)
	}

	longName := strings.Repeat("a", 20_000) + ".bin"
	longMatcher := newTestMatcher(
		t, []Rule{{Action: ActionExclude, Pattern: longName}}, MatcherOptions{},
	)
	assertMatch(t, longMatcher, longName, false, true)
}

// TestMatcherDefaultActionProvenance verifies defaults and caller slice isolation.
func TestMatcherDefaultActionProvenance(t *testing.T) {
	t.Parallel()

	for _, action := range []Action{ActionInclude, ActionExclude} {
		matcher := newTestMatcher(
			t,
			[]Rule{{
				Action:  ActionInclude,
				Pattern: "only",
			}},
			MatcherOptions{
				DefaultAction: action,
			},
		)

		result, err := matcher.Decide("missing", false)
		if err != nil || result.Action != action || result.Source != SourceNone ||
			result.RuleIndex != -1 || result.RulesFile != "" || result.Matched() {
			t.Fatalf("default Action(%s) decision=(%+v, %v)", action, result, err)
		}

		if result.Included() != (action == ActionInclude) || result.Excluded() != (action == ActionExclude) {
			t.Fatalf(
				"default Action(%s) predicates: included=%v excluded=%v",
				action,
				result.Included(),
				result.Excluded(),
			)
		}
	}

	rules := []Rule{{Action: ActionInclude, Pattern: "original"}}
	matcher := newTestMatcher(t, rules, MatcherOptions{DefaultAction: ActionExclude})
	rules[0] = Rule{Action: ActionExclude, Pattern: "changed"}
	result := assertMatch(t, matcher, "original", false, true)

	if result.Action != ActionInclude || result.RuleIndex != 0 || result.Source != SourceMatcher {
		t.Fatalf("compiled matcher retained mutated rules: %+v", result)
	}
}

// TestMatcherResourceLimits verifies compiled rule and pattern caps.
func TestMatcherResourceLimits(t *testing.T) {
	t.Parallel()

	if _, err := NewMatcher(make([]Rule, maxRules+1), MatcherOptions{}); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("too many rules error=%v, want ErrLimitExceeded", err)
	}

	if _, err := NewMatcher(
		[]Rule{{Action: ActionExclude, Pattern: strings.Repeat("a", maxPatternBytes+1)}},
		MatcherOptions{},
	); !errors.Is(
		err,
		ErrLimitExceeded,
	) {
		t.Fatalf("oversized pattern error=%v, want ErrLimitExceeded", err)
	}
}

// TestMatcherCompilationBudget verifies that all rules share the compilation limits.
func TestMatcherCompilationBudget(t *testing.T) {
	t.Parallel()

	const braceGroups = 8 // Eight binary groups yield 256 alternatives.

	opts := MatcherOptions{EnableBraceExpansion: true}

	t.Run("patterns", func(t *testing.T) {
		t.Parallel()

		const ruleCount = maxCompiledPatterns / maxBraceExpansions

		pattern := strings.Repeat("{a,b}", braceGroups)
		rules := make([]Rule, ruleCount+1)

		for i := range ruleCount {
			rules[i] = Rule{Action: ActionExclude, Pattern: pattern}
		}

		matcher := newTestMatcher(t, rules[:ruleCount], opts)

		result := assertMatch(t, matcher, strings.Repeat("b", braceGroups), false, true)
		if result.RuleIndex != ruleCount-1 {
			t.Fatalf("winning rule=%d, want %d", result.RuleIndex, ruleCount-1)
		}

		rules[ruleCount] = Rule{Action: ActionExclude, Pattern: "x"}
		if matcher, err := NewMatcher(rules, opts); matcher != nil || !errors.Is(err, ErrLimitExceeded) {
			t.Fatalf("one pattern over budget: matcher non-nil=%t, error=%v", matcher != nil, err)
		}
	})

	t.Run("bytes", func(t *testing.T) {
		t.Parallel()

		const prefixBytes = maxCompiledPatternBytes/maxBraceExpansions - braceGroups

		prefix := strings.Repeat("é", prefixBytes/len("é"))
		direct := Rule{Action: ActionExclude, Pattern: "x"}
		expanded := Rule{Action: ActionExclude, Pattern: prefix + strings.Repeat("{a,b}", braceGroups)}
		matcher := newTestMatcher(t, []Rule{expanded}, opts)
		assertMatch(t, matcher, prefix+strings.Repeat("a", braceGroups), false, true)

		for _, rules := range [][]Rule{{direct, expanded}, {expanded, direct}} {
			if matcher, err := NewMatcher(rules, opts); matcher != nil || !errors.Is(err, ErrLimitExceeded) {
				t.Fatalf("one byte over budget: matcher non-nil=%t, error=%v", matcher != nil, err)
			}
		}
	})
}

// newTestMatcher constructs a matcher and fails the current test on error.
func newTestMatcher(t *testing.T, rules []Rule, options MatcherOptions) *Matcher {
	t.Helper()

	matcher, err := NewMatcher(rules, options)
	if err != nil {
		t.Fatalf("NewMatcher: %v", err)
	}

	return matcher
}

// assertMatch checks whether one candidate matches and returns its decision.
func assertMatch(t *testing.T, matcher *Matcher, candidate string, isDir bool, matched bool) MatchResult {
	t.Helper()

	result, err := matcher.Decide(candidate, isDir)
	if err != nil {
		t.Fatalf("Decide(%q, %v): %v", candidate, isDir, err)
	}

	if result.Matched() != matched {
		t.Fatalf("Decide(%q, %v).Matched=%v, want %v", candidate, isDir, result.Matched(), matched)
	}

	return result
}

// regexpReferenceMatch evaluates compiled strategy fields through RE2 for differential checks.
func regexpReferenceMatch(pattern compiledPattern, candidate string, isDir bool) bool {
	var body strings.Builder

	switch pattern.kind {
	case patternLiteral:
		body.WriteString(regexp.QuoteMeta(pattern.text))

	case patternSimpleStar:
		body.WriteString(regexp.QuoteMeta(pattern.text))
		body.WriteString(`[^/]*`)
		body.WriteString(regexp.QuoteMeta(pattern.suffix))

	case patternSimpleQuestion:
		writeGlobTokens := func(tokens []globToken) {
			for _, token := range tokens {
				if token.any {
					body.WriteString(`[^/]`)
				} else {
					body.WriteString(regexp.QuoteMeta(string(token.r)))
				}
			}
		}
		writeGlobTokens(pattern.prefixTokens)

		if pattern.hasStar {
			body.WriteString(`[^/]*`)
		}

		writeGlobTokens(pattern.suffixTokens)
	}

	expression := "^(?:" + body.String() + ")$"
	if pattern.componentOnly {
		expression = `(?:^|[\s\S]*/)(?:` + body.String() + ")$"
	}

	reference := regexp.MustCompile(expression)

	if !pattern.dirOnly {
		return reference.MatchString(candidate)
	}

	if isDir && reference.MatchString(candidate) {
		return true
	}

	for end := strings.IndexByte(candidate, '/'); end >= 0; {
		if reference.MatchString(candidate[:end]) {
			return true
		}

		next := strings.IndexByte(candidate[end+1:], '/')
		if next < 0 {
			break
		}

		end += next + 1
	}

	return false
}
