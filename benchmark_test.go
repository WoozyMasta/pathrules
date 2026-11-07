// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	// benchRuleCount is the number of rules used by matcher benchmarks.
	benchRuleCount = 96
	// benchPathCount is the number of paths used by matcher benchmarks.
	benchPathCount = 512
	// benchDirEntries is the number of entries used by provider benchmarks.
	benchDirEntries = 256
)

var (
	// benchDecisionSink stores benchmark decisions to prevent dead-code elimination.
	benchDecisionSink MatchResult
	// benchCountSink stores benchmark counts to prevent dead-code elimination.
	benchCountSink int
)

// benchmarkPath pairs one root-relative candidate with its known filesystem kind.
type benchmarkPath struct {
	path  string // slash-separated path passed to Matcher or Provider.Decide.
	isDir bool   // candidate kind supplied to the decision API.
}

// BenchmarkParseRules measures parsing generated rule sources.
func BenchmarkParseRules(b *testing.B) {
	src := buildBenchmarkRulesSource()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		rules, err := ParseRulesString(src, ParseOptions{})
		if err != nil {
			b.Fatal(err)
		}

		if len(rules) == 0 {
			b.Fatal("empty rules")
		}
	}
}

// BenchmarkNewMatcher measures matcher construction for generated rules.
func BenchmarkNewMatcher(b *testing.B) {
	rules, err := ParseRulesString(buildBenchmarkRulesSource(), ParseOptions{})
	if err != nil {
		b.Fatal(err)
	}

	opts := MatcherOptions{
		DefaultAction: ActionInclude,
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		m, err := NewMatcher(rules, opts)
		if err != nil {
			b.Fatal(err)
		}

		if m == nil {
			b.Fatal("nil matcher")
		}
	}
}

// BenchmarkMatcherDecide measures decisions across generated paths.
func BenchmarkMatcherDecide(b *testing.B) {
	rules, err := ParseRulesString(buildBenchmarkRulesSource(), ParseOptions{})
	if err != nil {
		b.Fatal(err)
	}

	m, err := NewMatcher(rules, MatcherOptions{
		DefaultAction: ActionInclude,
	})
	if err != nil {
		b.Fatal(err)
	}

	paths := benchmarkPaths()
	for _, candidate := range paths {
		if _, err := m.Decide(candidate.path, candidate.isDir); err != nil {
			b.Fatal(err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		candidate := paths[i%len(paths)]
		benchDecisionSink, _ = m.Decide(candidate.path, candidate.isDir)
	}
}

// BenchmarkMatcherDecide1000RulesNoMatch measures a full scan without a rule match.
func BenchmarkMatcherDecide1000RulesNoMatch(b *testing.B) {
	m, err := NewMatcher(buildNoMatchRules(1000), MatcherOptions{
		DefaultAction: ActionInclude,
	})
	if err != nil {
		b.Fatal(err)
	}

	const path = "no_match.bin"

	if _, err := m.Decide(path, false); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		benchDecisionSink, _ = m.Decide(path, false)
	}
}

// BenchmarkProviderDecideCached measures decisions with cached directory matchers.
func BenchmarkProviderDecideCached(b *testing.B) {
	root := b.TempDir()
	prepareProviderBenchTree(b, root)

	p, err := NewProvider(os.DirFS(root), ProviderOptions{
		RulesFileName: ".pboignore",
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		b.Fatal(err)
	}

	paths := benchmarkPaths()

	// Warm every directory key used by the timed path cycle.
	for _, candidate := range paths {
		if _, err := p.Decide(candidate.path, candidate.isDir); err != nil {
			b.Fatal(err)
		}
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		candidate := paths[i%len(paths)]

		res, err := p.Decide(candidate.path, candidate.isDir)
		if err != nil {
			b.Fatal(err)
		}

		benchDecisionSink = res
	}
}

// BenchmarkProviderDecideInDirBatch measures batched decisions for directory entries.
func BenchmarkProviderDecideInDirBatch(b *testing.B) {
	root := b.TempDir()
	prepareProviderBenchTree(b, root)

	p, err := NewProvider(os.DirFS(root), ProviderOptions{
		RulesFileName: ".pboignore",
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		b.Fatal(err)
	}

	entries := benchmarkDirEntriesList(benchDirEntries)
	if _, err := p.DecideInDir("assets/group_007", entries); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		results, err := p.DecideInDir("assets/group_007", entries)
		if err != nil {
			b.Fatal(err)
		}

		included := 0

		for j := range results {
			if results[j].Included() {
				included++
			}
		}

		benchCountSink = included
	}
}

// BenchmarkProviderDecideDeepChain measures Decide cost
// for a path buried under a chain of nested directories that each carry their own rules file,
// like a large tree of layered .gitignore-style files.
// Roughly half the levels contribute a rule that actually matches on the way down,
// so the final decision is a genuine cumulative merge across the chain
// rather than only the deepest file mattering.
func BenchmarkProviderDecideDeepChain(b *testing.B) {
	const depth = 32

	root := b.TempDir()
	leafRelDir, leafName := buildDeepChainTree(b, root, depth)
	leafRel := leafRelDir + "/" + leafName

	p, err := NewProvider(os.DirFS(root), ProviderOptions{
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		b.Fatal(err)
	}

	if _, err := p.Decide(leafRel, false); err != nil {
		b.Fatal(err)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		res, err := p.Decide(leafRel, false)
		if err != nil {
			b.Fatal(err)
		}

		benchDecisionSink = res
	}
}

// buildDeepChainTree creates a chain of depth nested directories,
// each with its own rules file, and returns the leaf's relative directory and file name.
// Even levels contribute a filler exclude rule that never matches the leaf;
// odd levels contribute a filler include rule;
// the deepest level also excludes the leaf file itself so the final decision depends
// on that last directory's rules file being reached and merged with its ancestors.
func buildDeepChainTree(b *testing.B, root string, depth int) (relDir string, leafName string) {
	b.Helper()

	const leaf = "leaf.bin"

	dir := root
	names := make([]string, 0, depth)

	for i := range depth {
		name := fmt.Sprintf("lvl%03d", i)
		names = append(names, name)
		dir = filepath.Join(dir, name)

		if err := os.MkdirAll(dir, 0o750); err != nil {
			b.Fatal(err)
		}

		var rules string

		if i%2 == 0 {
			rules = fmt.Sprintf("*.tmp_%03d\n", i)
		} else {
			rules = fmt.Sprintf("!keep_%03d.bin\n*.bak_%03d\n", i, i)
		}

		if i == depth-1 {
			rules += leaf + "\n"
		}

		if err := os.WriteFile(filepath.Join(dir, defaultRulesFileName), []byte(rules), 0o600); err != nil {
			b.Fatal(err)
		}
	}

	return strings.Join(names, "/"), leaf
}

// buildNoMatchRules creates exact-match rules unrelated to the benchmark path.
func buildNoMatchRules(ruleCount int) []Rule {
	rules := make([]Rule, ruleCount)
	for i := range rules {
		rules[i] = Rule{Action: ActionExclude, Pattern: fmt.Sprintf("filler_%04d.bin", i)}
	}

	return rules
}

// buildBenchmarkRulesSource creates mixed textual rule input for benchmarks.
func buildBenchmarkRulesSource() string {
	var sb strings.Builder

	sb.Grow(benchRuleCount * 18)

	sb.WriteString("# bench rules\n")
	sb.WriteString("*.tmp\n")
	sb.WriteString("!keep.tmp\n")
	sb.WriteString("assets/group_007/**\n")
	sb.WriteString("!assets/group_007/keep_*.paa\n")
	sb.WriteString("/scripts/module_010/*.c\n")
	sb.WriteString("build_003/\n")
	sb.WriteString("!docs/section_000/**/*.md\n")

	for i := 7; i < benchRuleCount; i++ {
		switch i % 8 {
		case 0:
			_, _ = fmt.Fprintf(&sb, "assets/group_%03d/**/*.paa\n", i%37)

		case 1:
			_, _ = fmt.Fprintf(&sb, "!assets/group_%03d/keep_*.paa\n", i%37)

		case 2:
			_, _ = fmt.Fprintf(&sb, "/scripts/module_%03d/*.c\n", i%71)

		case 3:
			_, _ = fmt.Fprintf(&sb, "build_%03d/\n", i%29)

		case 4:
			_, _ = fmt.Fprintf(&sb, "data/class_[0-9][0-9]/file_%03d_[0-9].bin\n", i%53)

		case 5:
			_, _ = fmt.Fprintf(&sb, "!docs/section_%03d/**/*.md\n", i%41)

		case 6:
			_, _ = fmt.Fprintf(&sb, "NOTICE_%03d.txt\n", i%23)

		default:
			_, _ = fmt.Fprintf(&sb, "docs/section_%03d/\n", i%41)
		}
	}

	return sb.String()
}

// benchmarkPaths creates mixed file and directory candidates for benchmarks.
func benchmarkPaths() []benchmarkPath {
	paths := make([]benchmarkPath, 0, benchPathCount)
	for i := range benchPathCount {
		var candidate benchmarkPath

		switch i % 10 {
		case 0:
			candidate.path = fmt.Sprintf("assets/group_%03d/textures/tex_%05d.paa", i%37, i)

		case 1:
			candidate.path = fmt.Sprintf("assets/group_%03d/keep_%05d.paa", i%37, i)

		case 2:
			candidate.path = fmt.Sprintf("assets/group_%03d/generated", i%37)
			candidate.isDir = true

		case 3:
			candidate.path = fmt.Sprintf("scripts/module_%03d/main_%02d.c", i%71, i%19)

		case 4:
			candidate.path = fmt.Sprintf("scripts/module_%03d/private", i%71)
			candidate.isDir = true

		case 5:
			candidate.path = fmt.Sprintf("build_%03d/cache_%04d.bin", i%29, i)

		case 6:
			candidate.path = fmt.Sprintf("data/class_%02d/file_%03d_%d.bin", i%11, i%53, i%10)

		case 7:
			candidate.path = fmt.Sprintf("docs/section_%03d/chapter_%02d/README file.md", i%41, i%17)

		case 8:
			candidate.path = fmt.Sprintf("docs/section_%03d/chapter_%02d", i%41, i%17)
			candidate.isDir = true

		default:
			switch i % 30 {
			case 9:
				candidate.path = fmt.Sprintf("NOTICE_%03d.txt", i%23)

			case 19:
				candidate.path = fmt.Sprintf("cache_%05d.tmp", i)

			default:
				candidate.path = "keep.tmp"
			}
		}

		paths = append(paths, candidate)
	}

	return paths
}

// benchmarkDirEntriesList creates representative directory entries for benchmarks.
func benchmarkDirEntriesList(entryCount int) []DirEntry {
	entries := make([]DirEntry, 0, entryCount)
	for i := range entryCount {
		name := fmt.Sprintf("tex_%05d.paa", i)
		isDir := false

		switch i % 16 {
		case 0:
			name = fmt.Sprintf("keep_%05d.paa", i)

		case 1:
			name = fmt.Sprintf("cache_%05d", i)
			isDir = true

		case 2:
			name = fmt.Sprintf("preview_%05d", i)

			isDir = true

		case 3:
			name = fmt.Sprintf("keep_%05d.paa", i)
		}

		entries = append(entries, DirEntry{
			Name:  name,
			IsDir: isDir,
		})
	}

	return entries
}

// prepareProviderBenchTree creates the directory rules used by provider benchmarks.
func prepareProviderBenchTree(b *testing.B, root string) {
	b.Helper()

	for _, dir := range []string{
		"assets/group_007",
		"scripts/module_010/private",
		"docs/section_000/chapter_01",
		"docs/section_005",
	} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o750); err != nil {
			b.Fatal(err)
		}
	}

	rootRules := "*.tmp\n!keep.tmp\nbuild_*/\nassets/group_007/**\n!assets/group_007/keep_*.paa\n"
	if err := os.WriteFile(
		filepath.Join(root, ".pboignore"),
		[]byte(rootRules),
		0o600,
	); err != nil {
		b.Fatal(err)
	}

	localRules := []struct {
		name  string // path relative to the benchmark root.
		rules string // rule source written to that path.
	}{
		{name: "assets/.pboignore", rules: "group_*/generated/\n"},
		{name: "assets/group_007/.pboignore", rules: "cache_*/\npreview_*/\n!keep_*.paa\n"},
		{name: "scripts/.pboignore", rules: "!module_010/*.c\nmodule_010/private/\n"},
		{name: "scripts/module_010/.pboignore", rules: "private/**\n!main_*.c\n"},
		{
			name:  "docs/section_000/.pboignore",
			rules: "# retain Markdown documentation\n!**/*.md\nchapter_01/drafts/\n",
		},
		{name: "docs/section_000/chapter_01/.pboignore", rules: "!README*.md\n"},
		{name: "docs/section_005/.pboignore", rules: "*.md\n!README*.md\n"},
	}
	for _, local := range localRules {
		if err := os.WriteFile(filepath.Join(root, local.name), []byte(local.rules), 0o600); err != nil {
			b.Fatal(err)
		}
	}
}
