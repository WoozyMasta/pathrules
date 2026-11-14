// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"bytes"
	"errors"
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
	"unicode/utf8"
)

const (
	// fuzzMaxRuleTextLen limits rule text size in fuzz tests.
	fuzzMaxRuleTextLen = 32 * 1024
	// fuzzMaxPathLen limits path size in fuzz tests.
	fuzzMaxPathLen = 8 * 1024
	// fuzzMaxRuleCount limits generated rule counts in fuzz tests.
	fuzzMaxRuleCount = 2000
	// fuzzGarbagePath is an adversarial candidate path: embedded NUL,
	// an escape control character, and an invalid UTF-8 byte.
	fuzzGarbagePath = "\x00weird\x1bpath\xff"
)

// fuzzGarbageSeeds are adversarial rule-file contents simulating
// a corrupted or binary file being mistaken for a rules file:
// raw binary bytes, invalid UTF-8 sequences, an embedded NUL byte, a UTF-8 BOM,
// control characters (ESC/BEL/vertical tab), lone CR without LF,
// and one very long line with no newline at all
// (which should hit the configured line-size limit).
var fuzzGarbageSeeds = []string{
	string([]byte{0x00, 0x01, 0x02, 0x03, 0x04, 0xff, 0xfe, 0xfd, 0x7f}),
	"\xef\xbb\xbf*.tmp\n",
	"\x80\x81\x82\xc0\xaf\n",
	"file\x00name.txt\n*.tmp\x00\n",
	"*.tmp\r\r\r!keep.tmp",
	"\x1b[31m*.tmp\x07\x0b\x0c\n",
	strings.Repeat("a", 70*1024),
}

// FuzzParseRules feeds arbitrary bytes through ParseRules and makes sure the parser never panics,
// and that every successfully parsed rule set either compiles or fails compilation with a normal error.
func FuzzParseRules(f *testing.F) {
	seeds := make([]string, 0, 8+len(fuzzGarbageSeeds))
	seeds = append(seeds,
		"",
		"# comment only\n",
		"*.tmp\n!keep.tmp\n",
		"\\#not-a-comment\n\\!not-a-negation\n",
		"build/\n/config/*.cpp\n",
		"file[0-2].txt\n",
		"trailing space \n",
		"assets/group/**\n!assets/group/keep_*.paa\n",
	)
	seeds = append(seeds, fuzzGarbageSeeds...)

	for _, s := range seeds {
		f.Add([]byte(s))
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		// No size skip here: ParseRules is a bounded O(n) scan
		// and must handle oversized/garbage input
		// as a normal error, not a panic.
		rules, err := ParseRules(bytes.NewReader(data), ParseOptions{})
		if err != nil {
			return
		}

		if len(rules) > fuzzMaxRuleCount {
			t.Skip("too many rules for fuzz budget")
		}

		// Compile errors are expected for some parsed patterns
		// (e.g. empty after normalization); the invariant here is only "never panics".
		_, _ = NewMatcher(rules, MatcherOptions{DefaultAction: ActionInclude})
	})
}

// FuzzNewMatcher feeds arbitrary rule-file text through the parser
// and compiler and makes sure compilation never panics and never hangs.
func FuzzNewMatcher(f *testing.F) {
	seeds := make([]string, 0, 7+len(fuzzGarbageSeeds))
	seeds = append(seeds,
		"*.tmp\n!keep.tmp\nbuild/\n!build/keep.txt\n",
		"/config/*.cpp\n",
		"file[0-2].txt\n",
		"assets/group/**\n",
		"scripts/module_010/*.c\n",
		"data/file_[0-9].bin\n",
		"!docs/section/**/*.md\n",
	)
	seeds = append(seeds, fuzzGarbageSeeds...)

	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > fuzzMaxRuleTextLen {
			t.Skip("input too large for fuzz budget")
		}

		rules, err := ParseRulesString(src, ParseOptions{})
		if err != nil {
			return
		}

		if len(rules) > fuzzMaxRuleCount {
			t.Skip("too many rules for fuzz budget")
		}

		m, err := NewMatcher(rules, MatcherOptions{DefaultAction: ActionInclude})
		if err != nil {
			return
		}

		if m == nil {
			t.Fatal("NewMatcher returned nil matcher with nil error")
		}
	})
}

// FuzzMatcherDecide checks Matcher.Decide against an independent bounded glob reference.
func FuzzMatcherDecide(f *testing.F) {
	f.Add("*.tmp\n!keep.tmp\n", "keep.tmp", false, false)
	f.Add("build/\n!build/keep.txt\n", "build/keep.txt", false, false)
	f.Add("/config/*.cpp\n", "config/server.cpp", false, true)
	f.Add("**/docs/?é.txt\n", "x/docs/aé.txt", false, false)
	f.Add("**/docs/**/keep.txt\n", "docs/a/keep.txt", false, false)
	f.Add("a/?/b\n", "a/\n/b", false, false)
	f.Add("file?.txt\n", "fileé.txt", false, false)
	f.Add("*.md\n", "docs/a*b.md", false, false)
	f.Add("/docs/*.md\n", "docs/sub/readme.md", false, false)
	f.Add("escaped\\*.txt\n", "escaped*.txt", false, false)
	f.Add("file[0-2].txt\n", `src\MAIN.CPP`, false, false)
	f.Add("/README{,.md}\n", "README.MD", false, true)

	for _, s := range fuzzGarbageSeeds {
		f.Add(s, fuzzGarbagePath, false, false)
	}

	f.Fuzz(func(t *testing.T, ruleText string, path string, isDir, caseInsensitive bool) {
		if len(ruleText) > fuzzMaxRuleTextLen || len(path) > fuzzMaxPathLen {
			t.Skip("input too large for fuzz budget")
		}

		rules, err := ParseRulesString(ruleText, ParseOptions{})
		if err != nil {
			return
		}

		if len(rules) > fuzzMaxRuleCount {
			t.Skip("too many rules for fuzz budget")
		}

		m, err := NewMatcher(rules, MatcherOptions{
			DefaultAction:        ActionInclude,
			CaseInsensitive:      caseInsensitive,
			EnableBraceExpansion: strings.Contains(ruleText, "{"),
		})
		if err != nil {
			return
		}

		res, err := m.Decide(path, isDir)
		if err != nil {
			return
		}

		if fuzzReferencePath(path) && fuzzReferenceRules(rules) {
			want := fuzzReferenceDecision(rules, path, isDir, caseInsensitive, ActionInclude)
			if res != want {
				t.Fatalf("Decide(%q, %v) = %+v, reference = %+v", path, isDir, res, want)
			}
		}

		if res.RuleIndex < -1 {
			t.Fatalf("RuleIndex=%d, want >= -1", res.RuleIndex)
		}

		if !res.Matched() && res.RuleIndex != -1 {
			t.Fatalf("Matched=false but RuleIndex=%d, want -1", res.RuleIndex)
		}

		if res.Matched() && (res.RuleIndex < 0 || res.RuleIndex >= len(rules)) {
			t.Fatalf("Matched=true but RuleIndex=%d out of range [0,%d)", res.RuleIndex, len(rules))
		}
	})
}

// FuzzExpandBraces feeds arbitrary pattern text through expandBraces
// and checks it never panics, never hangs, and only ever returns either a non-empty result
// bounded by maxBraceExpansions or an ErrInvalidPattern.
func FuzzExpandBraces(f *testing.F) {
	seeds := []string{
		"",
		"foo{bar}.txt",
		"*.{md,txt}",
		"README{,.md,.txt}",
		"{foo,bar}-{one,two}",
		"a/{b,c}/d",
		"foo.{md,{adoc,asciidoc}}",
		"{a,b,c,d,e,f,g,h,i,j}{a,b,c,d,e,f,g,h,i,j}{a,b,c,d,e,f,g,h,i,j}",
		"{{{{{{{{{{",
		"}}}}}}}}}}",
		strings.Repeat("{a,b}", 200),
		`foo\{bar\}.txt`,
		`{a\,b,c}`,
		"path/[{,}]file",
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, pattern string) {
		if len(pattern) > fuzzMaxRuleTextLen {
			t.Skip("input too large for fuzz budget")
		}

		result, err := expandBraces(pattern)
		if err != nil {
			return
		}

		if len(result) == 0 {
			t.Fatalf("expandBraces(%q) returned no alternatives and no error", pattern)
		}

		if len(result) > maxBraceExpansions {
			t.Fatalf("expandBraces(%q) returned %d alternatives, want <= %d",
				pattern, len(result), maxBraceExpansions)
		}
	})
}

// FuzzProviderDecide feeds arbitrary root/subdirectory rules file content
// and an arbitrary relative path through Provider.Decide,
// and checks it never panics and respects the same MatchResult invariants as Matcher.Decide.
func FuzzProviderDecide(f *testing.F) {
	f.Add("*.tmp\n", "!keep.tmp\n", "keep.tmp")
	f.Add("# root\n*.tmp", "!other.tmp\n# skipped\n!keep.tmp", "keep.tmp")
	f.Add("build/\n", "", "build/a.txt")
	f.Add("", "", "../escape.txt")
	f.Add("", "", "/etc/passwd")
	f.Add("", "", "")

	for _, s := range fuzzGarbageSeeds {
		f.Add(s, s, fuzzGarbagePath)
	}

	f.Fuzz(func(t *testing.T, rootRules string, subRules string, relPath string) {
		if len(rootRules) > fuzzMaxRuleTextLen ||
			len(subRules) > fuzzMaxRuleTextLen ||
			len(relPath) > fuzzMaxPathLen {
			t.Skip("input too large for fuzz budget")
		}

		p, err := NewProvider(fstest.MapFS{
			defaultRulesFileName:          &fstest.MapFile{Data: []byte(rootRules)},
			"sub/" + defaultRulesFileName: &fstest.MapFile{Data: []byte(subRules)},
		}, ProviderOptions{
			MatcherOptions: MatcherOptions{DefaultAction: ActionInclude},
		})
		if err != nil {
			return
		}

		compareProviderDecisions(t, p, relPath)
	})
}

// fuzzReferenceRules supports UTF-8 literals, *, ?, and whole-component **.
// It excludes classes, escapes and braces;
// references are limited to 16 rules of at most 64 bytes each,
// with candidate paths limited to 128 bytes.
func fuzzReferenceRules(rules []Rule) bool {
	if len(rules) > 16 {
		return false
	}

	for _, rule := range rules {
		if rule.Action != ActionInclude && rule.Action != ActionExclude {
			return false
		}

		pattern := rule.Pattern
		if len(pattern) > 64 || !utf8.ValidString(pattern) ||
			strings.ContainsAny(pattern, "\\[]{}\x00\r\n") {
			return false
		}

		body := strings.TrimPrefix(pattern, "/")
		body = strings.TrimSuffix(body, "/")

		if body == "" {
			return false
		}

		for _, component := range strings.Split(body, "/") {
			if component == "" || component == "." || component == ".." {
				return false
			}

			if strings.Contains(component, "**") && component != "**" {
				return false
			}
		}
	}

	return true
}

// fuzzReferencePath checks the bounded reference grammar for candidate paths.
func fuzzReferencePath(candidate string) bool {
	return len(candidate) <= 128 && fuzzValidPath(candidate)
}

// fuzzValidPath checks canonical virtual path syntax without a reference-cost limit.
func fuzzValidPath(candidate string) bool {
	if !utf8.ValidString(candidate) || candidate == "" || strings.ContainsRune(candidate, 0) {
		return false
	}

	for _, component := range strings.Split(candidate, "/") {
		if component == "" || component == "." || component == ".." {
			return false
		}
	}

	return true
}

// fuzzReferenceDecision applies the reference rules in source order.
func fuzzReferenceDecision(rules []Rule, candidate string, isDir, fold bool, defaultAction Action) MatchResult {
	result := MatchResult{
		RuleIndex: -1,
		Action:    defaultAction,
		Source:    SourceNone,
	}

	for i, rule := range rules {
		if fuzzReferenceRule(rule.Pattern, candidate, isDir, fold) {
			result = MatchResult{
				RuleIndex: i,
				Action:    rule.Action,
				Source:    SourceMatcher,
			}
		}
	}

	return result
}

// fuzzReferenceRule evaluates one anchored or basename rule and its directories.
func fuzzReferenceRule(pattern, candidate string, isDir, fold bool) bool {
	anchored := strings.HasPrefix(pattern, "/") || strings.Contains(strings.Trim(pattern, "/"), "/")
	dirOnly := strings.HasSuffix(pattern, "/")
	pattern = strings.Trim(pattern, "/")
	patterns := strings.Split(pattern, "/")
	paths := strings.Split(candidate, "/")

	if fold {
		for i := range patterns {
			patterns[i] = fuzzASCIILower(patterns[i])
		}

		for i := range paths {
			paths[i] = fuzzASCIILower(paths[i])
		}
	}

	for end := 1; end <= len(paths); end++ {
		if dirOnly && end == len(paths) && !isDir {
			continue
		}

		if !dirOnly && end != len(paths) {
			continue
		}

		start, stop := 0, 1
		if !anchored && len(patterns) == 1 {
			start, stop = end-1, end
		}

		for ; start < stop; start++ {
			if fuzzMatchComponents(patterns, paths[start:end]) {
				return true
			}
		}
	}

	return false
}

// fuzzMatchComponents matches path components, including recursive **.
func fuzzMatchComponents(patterns, paths []string) bool {
	type state struct{ pattern, path int }

	memo := make(map[state]bool)
	seen := make(map[state]bool)

	var match func(int, int) bool

	match = func(pi, si int) bool {
		key := state{pi, si}
		if seen[key] {
			return memo[key]
		}

		seen[key] = true
		ok := false

		switch {
		case pi == len(patterns):
			ok = si == len(paths)

		case patterns[pi] == "**":
			if pi == len(patterns)-1 {
				ok = si < len(paths) && (match(pi+1, si+1) || match(pi, si+1))
			} else {
				ok = match(pi+1, si) || (si < len(paths) && match(pi, si+1))
			}

		case si < len(paths):
			ok = fuzzMatchComponent(patterns[pi], paths[si]) && match(pi+1, si+1)
		}

		memo[key] = ok

		return ok
	}

	return match(0, 0)
}

// fuzzMatchComponent matches literals, * and ? by rune using memoized search.
func fuzzMatchComponent(pattern, candidate string) bool {
	p, s := []rune(pattern), []rune(candidate)

	type state struct{ pattern, path int }

	memo := make(map[state]bool)
	seen := make(map[state]bool)

	var match func(int, int) bool

	match = func(pi, si int) bool {
		key := state{pi, si}
		if seen[key] {
			return memo[key]
		}

		seen[key] = true
		ok := false

		switch {
		case pi == len(p):
			ok = si == len(s)

		case p[pi] == '*':
			ok = match(pi+1, si) || (si < len(s) && match(pi, si+1))

		case si < len(s) && (p[pi] == '?' || p[pi] == s[si]):
			ok = match(pi+1, si+1)
		}

		memo[key] = ok

		return ok
	}

	return match(0, 0)
}

// fuzzASCIILower folds ASCII letters for the independent reference matcher.
func fuzzASCIILower(value string) string {
	bytes := []byte(value)
	for i, char := range bytes {
		if char >= 'A' && char <= 'Z' {
			bytes[i] += 'a' - 'A'
		}
	}

	return string(bytes)
}

// compareProviderDecisions checks single, prepared and batch Provider parity.
func compareProviderDecisions(t *testing.T, p *Provider, name string) {
	t.Helper()

	if strings.Contains(name, "/") {
		if !fuzzValidPath(name) {
			_, pathErr := p.Decide(name, false)
			if !errors.Is(pathErr, ErrInvalidPath) {
				t.Fatalf("invalid candidate %q error=%v, want ErrInvalidPath", name, pathErr)
			}
		}

		prepared, err := p.ForDir(".")
		if err == nil {
			_, preparedErr := prepared.Decide(name, false)
			_, batchErr := p.DecideInDir(".", []DirEntry{{Name: name}})

			if !sameProviderError(preparedErr, batchErr) ||
				!errors.Is(preparedErr, ErrInvalidEntryName) {
				t.Fatalf(
					"invalid-entry error parity for %q: prepared=%v batch=%v",
					name, preparedErr, batchErr,
				)
			}
		}

		name = "file.txt"
	} else if name == "" || name == "." || name == ".." ||
		strings.ContainsRune(name, 0) || !utf8.ValidString(name) {
		checkProviderErrorParity(t, p, name)

		name = "file.txt"
	}

	single, singleErr := p.Decide("sub/"+name, false)
	prepared, prepareErr := p.ForDir("sub")
	batch, batchErr := p.DecideInDir("sub", []DirEntry{{Name: name}})

	if prepareErr != nil {
		if !sameProviderError(singleErr, prepareErr) || !sameProviderError(singleErr, batchErr) {
			t.Fatalf(
				"provider error parity: single=%v prepared=%v batch=%v",
				singleErr, prepareErr, batchErr,
			)
		}

		return
	}

	preparedResult, preparedErr := prepared.Decide(name, false)
	if singleErr != nil || preparedErr != nil || batchErr != nil {
		if !sameProviderError(singleErr, preparedErr) || !sameProviderError(singleErr, batchErr) {
			t.Fatalf(
				"provider error parity: single=%v prepared=%v batch=%v",
				singleErr, preparedErr, batchErr,
			)
		}

		return
	}

	if len(batch) != 1 || single != preparedResult || single != batch[0] {
		t.Fatalf(
			"provider parity: single=%+v prepared=%+v batch=%+v",
			single, preparedResult, batch,
		)
	}

	if single.RuleIndex < -1 || (!single.Matched() && single.RuleIndex != -1) {
		t.Fatalf("invalid provider provenance: %+v", single)
	}
}

// checkProviderErrorParity compares errors for invalid candidate and entry names.
func checkProviderErrorParity(t *testing.T, p *Provider, name string) {
	t.Helper()

	_, singleErr := p.Decide(name, false)

	prepared, prepareErr := p.ForDir(".")
	if prepareErr != nil {
		return
	}

	_, preparedErr := prepared.Decide(name, false)
	_, batchErr := p.DecideInDir(".", []DirEntry{{Name: name}})

	if !sameProviderError(singleErr, preparedErr) || !sameProviderError(singleErr, batchErr) {
		t.Fatalf(
			"invalid-input error parity for %q: single=%v prepared=%v batch=%v",
			name,
			singleErr,
			preparedErr,
			batchErr,
		)
	}
}

// sameProviderError compares sentinel categories without depending on messages.
func sameProviderError(a, b error) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}

	if isInvalidProviderName(a) || isInvalidProviderName(b) {
		return isInvalidProviderName(a) && isInvalidProviderName(b)
	}

	for _, target := range []error{
		ErrInvalidPath,
		ErrInvalidEntryName,
		ErrInvalidRule,
		ErrInvalidPattern,
		ErrLimitExceeded,
	} {
		if errors.Is(a, target) || errors.Is(b, target) {
			return errors.Is(a, target) && errors.Is(b, target)
		}
	}

	return errors.Is(a, fs.ErrNotExist) == errors.Is(b, fs.ErrNotExist)
}

// isInvalidProviderName groups candidate and entry validation errors.
func isInvalidProviderName(err error) bool {
	return errors.Is(err, ErrInvalidPath) || errors.Is(err, ErrInvalidEntryName)
}
