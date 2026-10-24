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

// BenchmarkParseRulesCustomPrefixes measures parsing with non-default prefixes.
func BenchmarkParseRulesCustomPrefixes(b *testing.B) {
	src := buildBenchmarkRulesSource()
	src = strings.ReplaceAll(src, "#", ";;")
	src = strings.ReplaceAll(src, "!", "~")
	opts := ParseOptions{
		CommentPrefix:  ";;",
		NegationPrefix: "~",
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		rules, err := ParseRulesString(src, opts)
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

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		benchDecisionSink, _ = m.Decide(paths[i%len(paths)], false)
	}
}

// BenchmarkNewMatcherBraceExpansion measures the EnableBraceExpansion cost
// added on top of BenchmarkNewMatcher:
// same rule shapes, but every rule pattern carries a 3-alternative brace group.
func BenchmarkNewMatcherBraceExpansion(b *testing.B) {
	rules := buildBraceRules(benchRuleCount)

	opts := MatcherOptions{
		DefaultAction:        ActionInclude,
		EnableBraceExpansion: true,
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

// BenchmarkMatcherDecideBraceExpansion measures the EnableBraceExpansion
// cost added on top of BenchmarkMatcherDecide:
// same rule/path shapes, but every rule pattern carries a 3-alternative brace group.
func BenchmarkMatcherDecideBraceExpansion(b *testing.B) {
	rules := buildBraceRules(benchRuleCount)

	m, err := NewMatcher(rules, MatcherOptions{
		DefaultAction:        ActionInclude,
		EnableBraceExpansion: true,
	})
	if err != nil {
		b.Fatal(err)
	}

	paths := benchmarkPaths()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		benchDecisionSink, _ = m.Decide(paths[i%len(paths)], false)
	}
}

// BenchmarkNewMatcherRuleStyles compares matcher construction across rule styles.
func BenchmarkNewMatcherRuleStyles(b *testing.B) {
	const styleRuleCount = 100

	extensionRules, err := ExtensionRules(buildExtensionNames(styleRuleCount), ActionInclude)
	if err != nil {
		b.Fatal(err)
	}

	variants := []struct {
		name  string
		rules []Rule
	}{
		{"exact", buildExactRules(styleRuleCount)},
		{"glob", buildGlobRules(styleRuleCount)},
		{"regexp_heavy", buildRegexpHeavyRules(styleRuleCount)},
		{"extension_list", extensionRules},
	}

	for _, v := range variants {
		b.Run(v.name, func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()

			for i := 0; i < b.N; i++ {
				m, err := NewMatcher(v.rules, MatcherOptions{
					DefaultAction: ActionInclude,
				})
				if err != nil {
					b.Fatal(err)
				}

				if m == nil {
					b.Fatal("nil matcher")
				}
			}
		})
	}
}

// BenchmarkMatcherDecideByPosition measures matches at different rule positions.
func BenchmarkMatcherDecideByPosition(b *testing.B) {
	scenarios := []struct {
		name string
		path string
	}{
		{"match_first", "match_first.bin"},
		{"match_middle", "match_middle.bin"},
		{"match_last", "match_last.bin"},
		{"no_match", "no_match.bin"},
	}

	for _, ruleCount := range []int{10, 100, 1000} {
		m, err := NewMatcher(buildPositionalDecideRules(ruleCount), MatcherOptions{
			DefaultAction: ActionInclude,
		})
		if err != nil {
			b.Fatal(err)
		}

		for _, sc := range scenarios {
			b.Run(fmt.Sprintf("rules_%d/%s", ruleCount, sc.name), func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()

				for i := 0; i < b.N; i++ {
					benchDecisionSink, _ = m.Decide(sc.path, false)
				}
			})
		}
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

	// Warm provider cache before timed loop.
	for i := 0; i < len(paths) && i < 64; i++ {
		_, _ = p.Decide(paths[i], false)
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		res, err := p.Decide(paths[i%len(paths)], false)
		if err != nil {
			b.Fatal(err)
		}

		benchDecisionSink = res
	}
}

// BenchmarkProviderDecideCold measures decisions with a newly created provider.
func BenchmarkProviderDecideCold(b *testing.B) {
	root := b.TempDir()
	prepareProviderBenchTree(b, root)

	paths := benchmarkPaths()

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		p, err := NewProvider(os.DirFS(root), ProviderOptions{
			RulesFileName: ".pboignore",
			MatcherOptions: MatcherOptions{
				DefaultAction: ActionInclude,
			},
		})
		if err != nil {
			b.Fatal(err)
		}

		res, err := p.Decide(paths[i%len(paths)], false)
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

		// benchCountSink stores benchmark counts to prevent dead-code elimination.

		benchCountSink = included
	}
}

// BenchmarkProviderDecideInDirLoop measures per-entry decisions for a directory.
func BenchmarkProviderDecideInDirLoop(b *testing.B) {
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
	paths := make([]string, len(entries))

	for i := range entries {
		paths[i] = "assets/group_007/" + entries[i].Name
	}

	b.ReportAllocs()
	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		included := 0

		for j := range paths {
			res, err := p.Decide(paths[j], entries[j].IsDir)
			if err != nil {
				b.Fatal(err)
			}

			if res.Included() {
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
	for _, depth := range []int{8, 16, 32} {
		b.Run(fmt.Sprintf("depth_%d", depth), func(b *testing.B) {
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

			// Warm directory matcher cache before timed loops.
			if _, err := p.Decide(leafRel, false); err != nil {
				b.Fatal(err)
			}

			b.Run("Decide", func(b *testing.B) {
				b.ReportAllocs()
				b.ResetTimer()

				for i := 0; i < b.N; i++ {
					res, err := p.Decide(leafRel, false)
					if err != nil {
						b.Fatal(err)
					}

					benchDecisionSink = res
				}
			})

			b.Run("DecideInDir", func(b *testing.B) {
				entries := []DirEntry{{Name: leafName}}

				b.ReportAllocs()
				b.ResetTimer()

				for i := 0; i < b.N; i++ {
					results, err := p.DecideInDir(leafRelDir, entries)
					if err != nil {
						b.Fatal(err)
					}

					benchDecisionSink = results[0]
				}
			})
		})
	}
}

// BenchmarkNewProviderBaseRules measures provider construction with base rules.
func BenchmarkNewProviderBaseRules(b *testing.B) {
	root := b.TempDir()
	prepareProviderBenchTree(b, root)

	b.Run("empty", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()

		for i := 0; i < b.N; i++ {
			p, err := NewProvider(os.DirFS(root), ProviderOptions{
				RulesFileName: ".pboignore",
				MatcherOptions: MatcherOptions{
					DefaultAction: ActionInclude,
				},
			})
			if err != nil {
				b.Fatal(err)
			}

			if p == nil {
				b.Fatal("nil provider")
			}
		}
	})

	b.Run("non_empty", func(b *testing.B) {
		baseRules := []Rule{
			{Action: ActionInclude, Pattern: "*.paa"},
			{Action: ActionExclude, Pattern: "*.tmp"},
		}

		b.ReportAllocs()
		b.ResetTimer()

		for i := 0; i < b.N; i++ {
			p, err := NewProvider(os.DirFS(root), ProviderOptions{
				RulesFileName: ".pboignore",
				BaseRules:     baseRules,
				MatcherOptions: MatcherOptions{
					DefaultAction: ActionInclude,
				},
			})
			if err != nil {
				b.Fatal(err)
			}

			if p == nil {
				b.Fatal("nil provider")
			}
		}
	})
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

// buildExactRules creates exact-match rules for benchmarks.
func buildExactRules(ruleCount int) []Rule {
	rules := make([]Rule, ruleCount)
	for i := range rules {
		rules[i] = Rule{Action: ActionExclude, Pattern: fmt.Sprintf("path/to/file_%04d.bin", i)}
	}

	return rules
}

// buildGlobRules creates glob rules for benchmarks.
func buildGlobRules(ruleCount int) []Rule {
	rules := make([]Rule, ruleCount)
	for i := range rules {
		rules[i] = Rule{Action: ActionExclude, Pattern: fmt.Sprintf("assets/group_%03d/*.paa", i%37)}
	}

	return rules
}

// buildRegexpHeavyRules creates regexp-heavy rules for benchmarks.
func buildRegexpHeavyRules(ruleCount int) []Rule {
	rules := make([]Rule, ruleCount)
	for i := range rules {
		if i%2 == 0 {
			rules[i] = Rule{Action: ActionExclude, Pattern: fmt.Sprintf("data/file_%03d_[0-9].bin", i%53)}
		} else {
			rules[i] = Rule{Action: ActionInclude, Pattern: fmt.Sprintf("assets/**/group_%03d/*.paa", i%29)}
		}
	}

	return rules
}

// buildBraceRules builds ruleCount rules, each carrying a 3-alternative brace group,
// for EnableBraceExpansion benchmarks.
func buildBraceRules(ruleCount int) []Rule {
	rules := make([]Rule, ruleCount)
	for i := range rules {
		rules[i] = Rule{Action: ActionExclude, Pattern: fmt.Sprintf("assets/group_%03d/*.{paa,p3d,rvmat}", i%37)}
	}

	return rules
}

// buildExtensionNames creates extension-based paths for benchmarks.
func buildExtensionNames(count int) []string {
	exts := make([]string, count)
	for i := range exts {
		exts[i] = fmt.Sprintf("ext%03d", i)
	}

	return exts
}

// buildPositionalDecideRules builds ruleCount exact-match filler rules
// plus three distinct target rules at the first, middle, and last index,
// so Decide benchmarks can isolate the cost of matching near either end of the compiled rule slice.
func buildPositionalDecideRules(ruleCount int) []Rule {
	rules := make([]Rule, ruleCount)
	for i := range rules {
		rules[i] = Rule{Action: ActionExclude, Pattern: fmt.Sprintf("filler_%04d.bin", i)}
	}

	rules[0] = Rule{Action: ActionExclude, Pattern: "match_first.bin"}
	rules[ruleCount/2] = Rule{Action: ActionExclude, Pattern: "match_middle.bin"}
	rules[ruleCount-1] = Rule{Action: ActionExclude, Pattern: "match_last.bin"}

	return rules
}

// buildBenchmarkRulesSource creates textual rule input for benchmarks.
func buildBenchmarkRulesSource() string {
	var sb strings.Builder

	sb.Grow(benchRuleCount * 18)

	sb.WriteString("# bench rules\n")
	sb.WriteString("*.tmp\n")
	sb.WriteString("!keep.tmp\n")

	for i := range benchRuleCount {
		switch i % 6 {
		case 0:
			_, _ = fmt.Fprintf(&sb, "assets/group_%03d/**\n", i%37)

		case 1:
			_, _ = fmt.Fprintf(&sb, "!assets/group_%03d/keep_*.paa\n", i%37)

		case 2:
			_, _ = fmt.Fprintf(&sb, "/scripts/module_%03d/*.c\n", i%71)

		case 3:
			_, _ = fmt.Fprintf(&sb, "build_%03d/\n", i%29)

		case 4:
			_, _ = fmt.Fprintf(&sb, "data/file_%03d_[0-9].bin\n", i%53)

		default:
			_, _ = fmt.Fprintf(&sb, "!docs/section_%03d/**/*.md\n", i%41)
		}
	}

	return sb.String()
}

// benchmarkPaths creates representative paths for matcher benchmarks.
func benchmarkPaths() []string {
	paths := make([]string, 0, benchPathCount)
	for i := range benchPathCount {
		switch i % 7 {
		case 0:
			paths = append(paths, fmt.Sprintf("assets/group_%03d/tex_%05d.paa", i%37, i))

		case 1:
			paths = append(paths, fmt.Sprintf("assets/group_%03d/keep_%05d.paa", i%37, i))

		case 2:
			paths = append(paths, fmt.Sprintf("scripts/module_%03d/main_%02d.c", i%71, i%19))

		case 3:
			paths = append(paths, fmt.Sprintf("build_%03d/cache_%04d.bin", i%29, i))

		case 4:
			paths = append(paths, fmt.Sprintf("data/file_%03d_%d.bin", i%53, i%10))

		case 5:
			paths = append(paths, fmt.Sprintf("docs/section_%03d/chapter_%02d/readme.md", i%41, i%17))

		default:
			paths = append(paths, fmt.Sprintf("misc/file_%05d.txt", i))
		}
	}

	return paths
}

// benchmarkDirEntriesList creates representative directory entries for benchmarks.
func benchmarkDirEntriesList(entryCount int) []DirEntry {
	entries := make([]DirEntry, 0, entryCount)
	for i := range entryCount {
		name := fmt.Sprintf("tex_%05d.paa", i)
		if i%11 == 0 {
			name = fmt.Sprintf("keep_%05d.paa", i)
		}

		entries = append(entries, DirEntry{
			Name:  name,
			IsDir: false,
		})
	}

	return entries
}

// prepareProviderBenchTree creates the directory rules used by provider benchmarks.
func prepareProviderBenchTree(b *testing.B, root string) {
	b.Helper()

	if err := os.MkdirAll(filepath.Join(root, "assets"), 0o750); err != nil {
		b.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o750); err != nil {
		b.Fatal(err)
	}

	if err := os.MkdirAll(filepath.Join(root, "docs", "section_000"), 0o750); err != nil {
		b.Fatal(err)
	}

	rootRules := "*.tmp\nbuild_*/\nassets/group_007/**\n!assets/group_007/keep_*.paa\n"
	if err := os.WriteFile(
		filepath.Join(root, ".pboignore"),
		[]byte(rootRules),
		0o600,
	); err != nil {
		b.Fatal(err)
	}

	scriptsRules := "!module_010/*.c\nmodule_010/private/**\n"
	if err := os.WriteFile(
		filepath.Join(root, "scripts", ".pboignore"),
		[]byte(scriptsRules),
		0o600,
	); err != nil {
		b.Fatal(err)
	}

	docsRules := "# keep markdown docs\n!**/*.md\n"
	if err := os.WriteFile(
		filepath.Join(root, "docs", "section_000", ".pboignore"),
		[]byte(docsRules),
		0o600,
	); err != nil {
		b.Fatal(err)
	}
}
