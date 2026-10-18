// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"testing"
)

// TestProviderRecursiveOverrides verifies deeper rules override parent directory rules.
func TestProviderRecursiveOverrides(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeRulesFile(t, filepath.Join(root, ".pboignore"), "*.tmp\n")

	if err := os.MkdirAll(filepath.Join(root, "textures"), 0o750); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}

	writeRulesFile(t, filepath.Join(root, "textures", ".pboignore"), "!*.tmp\n")

	p, err := NewProvider(root, ProviderOptions{
		RulesFileName: ".pboignore",
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	if included, err := p.Included("a.tmp", false); err != nil || included {
		t.Fatalf("Included(a.tmp)=%v err=%v, want excluded", included, err)
	}

	if included, err := p.Included("textures/a.tmp", false); err != nil || !included {
		t.Fatalf("Included(textures/a.tmp)=%v err=%v, want included", included, err)
	}
}

// TestProviderCaseInsensitiveMatchingAcrossDirectoryLayers verifies one case policy across cached levels.
func TestProviderCaseInsensitiveMatchingAcrossDirectoryLayers(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeRulesFile(t, filepath.Join(root, ".rules"), "*.TMP\n")
	writeRulesFile(t, filepath.Join(root, "Textures", ".rules"), "!keep.TMP\n")

	provider, err := NewProvider(root, ProviderOptions{
		RulesFileName: ".rules",
		MatcherOptions: MatcherOptions{
			DefaultAction:   ActionInclude,
			CaseInsensitive: true,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	if included, err := provider.Included("Textures/a.tmp", false); err != nil || included {
		t.Fatalf("Included(Textures/a.tmp)=(%v, %v), want excluded", included, err)
	}

	if included, err := provider.Included("Textures/keep.tmp", false); err != nil || !included {
		t.Fatalf("Included(Textures/keep.tmp)=(%v, %v), want included", included, err)
	}

	results, err := provider.DecideInDir("Textures", []DirEntry{
		{Name: "a.tmp"},
		{Name: "keep.tmp"},
	})
	if err != nil || len(results) != 2 || results[0].Included() || !results[1].Included() {
		t.Fatalf("DecideInDir results=%+v err=%v", results, err)
	}
}

// TestProviderDirectoryDecisionSkipsItsOwnRules verifies directories use only their containing layers.
func TestProviderDirectoryDecisionSkipsItsOwnRules(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeRulesFile(t, filepath.Join(root, ".rules"), "*.tmp\n")
	writeRulesFile(t, filepath.Join(root, "sub", ".rules"), "invalid[\n")

	provider, err := NewProvider(root, ProviderOptions{RulesFileName: ".rules"})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	result, err := provider.Decide("sub", true)
	if err != nil || result.Matched() || !result.Included() {
		t.Fatalf("Decide(sub, true)=(%+v, %v), want default include without loading sub rules", result, err)
	}
}

// TestProviderDecisionProvenance verifies source metadata across provider layers.
func TestProviderDecisionProvenance(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeRulesFile(t, filepath.Join(root, ".rules"), "*.tmp\n")
	writeRulesFile(t, filepath.Join(root, "sub", ".rules"), "!keep.tmp\n")

	provider, err := NewProvider(
		root,
		ProviderOptions{
			RulesFileName: ".rules",
			BaseRules:     []Rule{{Action: ActionInclude, Pattern: "*.base"}},
			ParseOptions: ParseOptions{
				NegatedAction: ActionInclude,
			},
			MatcherOptions: MatcherOptions{DefaultAction: ActionExclude},
		},
	)
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	tests := []struct {
		path      string
		action    Action
		source    RuleSource
		ruleIndex int
		rulesFile string
	}{
		{path: "root.tmp", action: ActionExclude, source: SourceFile, ruleIndex: 0, rulesFile: ".rules"},
		{path: "asset.base", action: ActionInclude, source: SourceBase, ruleIndex: 0, rulesFile: ""},
		{path: "sub/keep.tmp", action: ActionInclude, source: SourceFile, ruleIndex: 0, rulesFile: "sub/.rules"},
		{path: "sub/other.tmp", action: ActionExclude, source: SourceFile, ruleIndex: 0, rulesFile: ".rules"},
		{path: "none.bin", action: ActionExclude, source: SourceNone, ruleIndex: -1, rulesFile: ""},
	}
	for _, test := range tests {
		result, err := provider.Decide(test.path, false)
		if err != nil {
			t.Fatalf("Decide(%q): %v", test.path, err)
		}

		if result.Action != test.action || result.Source != test.source ||
			result.RuleIndex != test.ruleIndex || result.RulesFile != test.rulesFile {
			t.Errorf(
				"Decide(%q)=%+v, want action=%s source=%s rule=%d file=%q",
				test.path,
				result,
				test.action,
				test.source,
				test.ruleIndex,
				test.rulesFile,
			)
		}
	}

	entries := []DirEntry{{Name: "keep.tmp"}, {Name: "other.tmp"}, {Name: "none.bin"}}

	results, err := provider.DecideInDir("sub", entries)
	if err != nil {
		t.Fatalf("DecideInDir: %v", err)
	}

	for i := range entries {
		want, err := provider.Decide("sub/"+entries[i].Name, entries[i].IsDir)
		if err != nil || results[i] != want {
			t.Errorf(
				"DecideInDir result[%d]=%+v, want Decide result %+v (err=%v)",
				i, results[i], want, err,
			)
		}
	}
}

// TestProviderParseOptionsPropagation verifies parse options apply to rules at every level.
func TestProviderParseOptionsPropagation(t *testing.T) {
	t.Parallel()

	for _, enableSymlinkEscapeCheck := range []bool{false, true} {
		t.Run(strconv.FormatBool(enableSymlinkEscapeCheck), func(t *testing.T) {
			t.Parallel()

			root := t.TempDir()
			// Only makes sense under an inverted PlainAction/NegatedAction mapping:
			// plain lines include, "!" excludes.
			writeRulesFile(t, filepath.Join(root, ".pboignore"), "*.c\n!*.tmp\n")
			writeRulesFile(t, filepath.Join(root, "sub", ".pboignore"), "*.h\n!*.bak\n")

			p, err := NewProvider(root, ProviderOptions{
				RulesFileName: ".pboignore",
				ParseOptions: ParseOptions{
					PlainAction:   ActionInclude,
					NegatedAction: ActionExclude,
				},
				MatcherOptions: MatcherOptions{
					DefaultAction: ActionExclude,
				},
				EnableSymlinkEscapeCheck: enableSymlinkEscapeCheck,
			})
			if err != nil {
				t.Fatalf("NewProvider: %v", err)
			}

			if included, err := p.Included("main.c", false); err != nil || !included {
				t.Fatalf("Included(main.c)=%v err=%v, want included", included, err)
			}

			if included, err := p.Included("a.tmp", false); err != nil || included {
				t.Fatalf("Included(a.tmp)=%v err=%v, want excluded", included, err)
			}

			if included, err := p.Included("sub/main.h", false); err != nil || !included {
				t.Fatalf("Included(sub/main.h)=%v err=%v, want included", included, err)
			}

			if included, err := p.Included("sub/a.bak", false); err != nil || included {
				t.Fatalf("Included(sub/a.bak)=%v err=%v, want excluded", included, err)
			}
		})
	}
}

// TestProviderValidatesOptionsWithoutBaseRules verifies constructor option checks are unconditional.
func TestProviderValidatesOptionsWithoutBaseRules(t *testing.T) {
	t.Parallel()

	for _, options := range []ProviderOptions{
		{ParseOptions: ParseOptions{CommentPrefix: "#", NegationPrefix: "#!"}},
		{MatcherOptions: MatcherOptions{DefaultAction: Action(99)}},
	} {
		if _, err := NewProvider(t.TempDir(), options); err == nil {
			t.Errorf("NewProvider(%+v) succeeded, want invalid options error", options)
		}
	}
}

// TestProviderMixesBaseAndFileRules verifies base and file rules are evaluated together.
func TestProviderMixesBaseAndFileRules(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeRulesFile(t, filepath.Join(root, ".rules"), "scripts/**\n!scripts/keep.c\n")

	p, err := NewProvider(root, ProviderOptions{
		RulesFileName: ".rules",
		BaseRules: []Rule{
			{Action: ActionInclude, Pattern: "*.c"},
		},
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionExclude,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	if included, err := p.Included("core/main.c", false); err != nil || !included {
		t.Fatalf("Included(core/main.c)=%v err=%v, want included", included, err)
	}

	if included, err := p.Included("scripts/main.c", false); err != nil || included {
		t.Fatalf("Included(scripts/main.c)=%v err=%v, want excluded", included, err)
	}

	if included, err := p.Included("scripts/keep.c", false); err != nil || !included {
		t.Fatalf("Included(scripts/keep.c)=%v err=%v, want included", included, err)
	}

	if included, err := p.Included("README.md", false); err != nil || included {
		t.Fatalf("Included(README.md)=%v err=%v, want excluded", included, err)
	}
}

// TestProviderDeepChainCumulativeMerge verifies rules accumulate along a deep directory chain.
func TestProviderDeepChainCumulativeMerge(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeRulesFile(t, filepath.Join(root, ".pboignore"), "*.tmp\n")
	writeRulesFile(t, filepath.Join(root, "a", ".pboignore"), "*.bak\n")
	writeRulesFile(t, filepath.Join(root, "a", "b", ".pboignore"), "!keep.tmp\n")
	writeRulesFile(t, filepath.Join(root, "a", "b", "c", ".pboignore"), "*.log\n")

	p, err := NewProvider(root, ProviderOptions{
		RulesFileName: ".pboignore",
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	// "a/b" re-includes keep.tmp; neither "a" nor "a/b/c" touch it,
	// so the mid-chain override must survive the intervening and trailing levels.
	if included, err := p.Included("a/b/c/keep.tmp", false); err != nil || !included {
		t.Fatalf("Included(a/b/c/keep.tmp)=%v err=%v, want included by mid-chain override", included, err)
	}

	// "other.tmp" matches none of the deeper overrides,
	// so the root-level exclude must still apply even though three more directory levels
	// of rules sit between the root and the file.
	if included, err := p.Included("a/b/c/other.tmp", false); err != nil || included {
		t.Fatalf("Included(a/b/c/other.tmp)=%v err=%v, want excluded by root rule", included, err)
	}
}

// TestProviderDeepestOverlappingRuleWins verifies the deepest matching rule determines the result.
func TestProviderDeepestOverlappingRuleWins(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeRulesFile(t, filepath.Join(root, ".pboignore"), "file.txt\n")
	writeRulesFile(t, filepath.Join(root, "a", ".pboignore"), "!file.txt\n")

	p, err := NewProvider(root, ProviderOptions{
		RulesFileName: ".pboignore",
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	if included, err := p.Included("a/file.txt", false); err != nil || !included {
		t.Fatalf("Included(a/file.txt)=%v err=%v, want included by deeper override", included, err)
	}

	if included, err := p.Included("file.txt", false); err != nil || included {
		t.Fatalf("Included(file.txt)=%v err=%v, want excluded by root rule", included, err)
	}
}

// TestProviderBaseRulesPersistThroughMultipleDirectoryLevels
// verifies base rules remain active at every depth.
func TestProviderBaseRulesPersistThroughMultipleDirectoryLevels(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeRulesFile(t, filepath.Join(root, ".rules"), "*.tmp\n")
	writeRulesFile(t, filepath.Join(root, "sub", ".rules"), "!keep.tmp\n")

	p, err := NewProvider(root, ProviderOptions{
		RulesFileName: ".rules",
		BaseRules: []Rule{
			{Action: ActionExclude, Pattern: "*.log"},
		},
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	// BaseRules exclude *.log; neither directory level's rules touch it,
	// so the base decision must survive through the "sub" directory's rules file.
	if included, err := p.Included("sub/app.log", false); err != nil || included {
		t.Fatalf("Included(sub/app.log)=%v err=%v, want excluded by base rules", included, err)
	}

	// Root excludes *.tmp, "sub" re-includes keep.tmp specifically:
	// deepest directory override still applies on top of BaseRules.
	if included, err := p.Included("sub/keep.tmp", false); err != nil || !included {
		t.Fatalf("Included(sub/keep.tmp)=%v err=%v, want included by deepest override", included, err)
	}
}

// TestProviderWithoutBaseRules verifies provider decisions work without base rules.
func TestProviderWithoutBaseRules(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeRulesFile(t, filepath.Join(root, ".rules"), "*.tmp\n")

	p, err := NewProvider(root, ProviderOptions{
		RulesFileName: ".rules",
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	if included, err := p.Included("a.tmp", false); err != nil || included {
		t.Fatalf("Included(a.tmp)=%v err=%v, want excluded", included, err)
	}

	if included, err := p.Included("a.txt", false); err != nil || !included {
		t.Fatalf("Included(a.txt)=%v err=%v, want included", included, err)
	}

	results, err := p.DecideInDir("", []DirEntry{{Name: "a.tmp"}, {Name: "a.txt"}})
	if err != nil {
		t.Fatalf("DecideInDir: %v", err)
	}

	if results[0].Included() || !results[1].Included() {
		t.Fatalf("unexpected DecideInDir results without base rules: %+v", results)
	}
}

// TestProviderRejectsTraversalPaths verifies paths escaping the root are rejected.
func TestProviderRejectsTraversalPaths(t *testing.T) {
	t.Parallel()

	p, err := NewProvider(t.TempDir(), ProviderOptions{})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	cases := []string{
		"",
		"../a.txt",
		"/etc/passwd",
		"a/../b.txt",
		".",
		"..",
	}

	for _, path := range cases {
		_, err := p.Decide(path, false)
		if !errors.Is(err, ErrPathOutsideRoot) {
			t.Fatalf("Decide(%q) err=%v, want ErrPathOutsideRoot", path, err)
		}
	}
}

// TestProviderRejectsWindowsAbsolutePath covers Windows drive-letter absolute paths,
// which filepath.IsAbs (and therefore cleanRelPath)
// only recognizes as absolute on windows GOOS builds.
func TestProviderRejectsWindowsAbsolutePath(t *testing.T) {
	t.Parallel()

	if runtime.GOOS != "windows" {
		t.Skip("filepath.IsAbs only treats drive-letter paths as absolute on windows")
	}

	p, err := NewProvider(t.TempDir(), ProviderOptions{})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	if _, err := p.Decide(`C:\Windows\System32\config`, false); !errors.Is(err, ErrPathOutsideRoot) {
		t.Fatalf(`Decide(C:\Windows\System32\config) err=%v, want ErrPathOutsideRoot`, err)
	}
}

// TestProviderCachesDirectoryMatchers verifies loaded directory matchers are reused.
func TestProviderCachesDirectoryMatchers(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	rulesPath := filepath.Join(root, ".rules")
	writeRulesFile(t, rulesPath, "*.tmp\n")

	p, err := NewProvider(root, ProviderOptions{
		RulesFileName: ".rules",
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	if included, err := p.Included("a.tmp", false); err != nil || included {
		t.Fatalf("Included(a.tmp)=%v err=%v, want excluded", included, err)
	}

	if err := os.Remove(rulesPath); err != nil {
		t.Fatalf("Remove rules file: %v", err)
	}

	// Cached matcher should still be used after the source file is removed.
	if included, err := p.Included("b.tmp", false); err != nil || included {
		t.Fatalf("Included(b.tmp)=%v err=%v, want excluded", included, err)
	}
}

// TestProviderDecideInDir verifies batch decisions use rules from the directory hierarchy.
func TestProviderDecideInDir(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	writeRulesFile(t, filepath.Join(root, ".pboignore"), "*.tmp\n")
	writeRulesFile(t, filepath.Join(root, "textures", ".pboignore"), "!*.tmp\n")

	p, err := NewProvider(root, ProviderOptions{
		RulesFileName: ".pboignore",
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	results, err := p.DecideInDir("textures", []DirEntry{
		{Name: "a.tmp", IsDir: false},
		{Name: "b.txt", IsDir: false},
	})
	if err != nil {
		t.Fatalf("DecideInDir: %v", err)
	}

	if len(results) != 2 {
		t.Fatalf("len(results)=%d, want 2", len(results))
	}

	if !results[0].Included() {
		t.Fatalf("textures/a.tmp must be included by local override")
	}

	if !results[1].Included() {
		t.Fatalf("textures/b.txt must stay included by default")
	}
}

// TestProviderDecideInDirRejectsInvalidEntry verifies invalid entry names return an error.
func TestProviderDecideInDirRejectsInvalidEntry(t *testing.T) {
	t.Parallel()

	p, err := NewProvider(t.TempDir(), ProviderOptions{})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	_, err = p.DecideInDir("", []DirEntry{
		{Name: "ok.txt"},
		{Name: "../bad.txt"},
	})
	if !errors.Is(err, ErrInvalidEntryName) {
		t.Fatalf("DecideInDir err=%v, want ErrInvalidEntryName", err)
	}
}

// TestProviderRejectsInvalidRulesFileName verifies unsafe rules file names are rejected.
func TestProviderRejectsInvalidRulesFileName(t *testing.T) {
	t.Parallel()

	_, err := NewProvider(t.TempDir(), ProviderOptions{
		RulesFileName: "../outside.rules",
	})
	if !errors.Is(err, ErrInvalidRulesFileName) {
		t.Fatalf("NewProvider err=%v, want ErrInvalidRulesFileName", err)
	}
}

// TestProviderAllowsRulesSymlinkEscapeByDefault verifies symlink escapes are allowed by default.
func TestProviderAllowsRulesSymlinkEscapeByDefault(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	outside := t.TempDir()

	writeRulesFile(t, filepath.Join(outside, ".rules"), "*.tmp\n")

	linkPath := filepath.Join(root, "linked")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skipf("symlink not available: %v", err)
	}

	p, err := NewProvider(root, ProviderOptions{
		RulesFileName: ".rules",
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	included, err := p.Included("linked/file.tmp", false)
	if err != nil {
		t.Fatalf("Included err=%v, want nil", err)
	}

	if included {
		t.Fatalf("linked/file.tmp must be excluded by linked rules when check is disabled")
	}
}

// TestProviderRejectsRulesSymlinkEscapeWhenEnabled verifies configured symlink escape checks.
func TestProviderRejectsRulesSymlinkEscapeWhenEnabled(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	outside := t.TempDir()

	writeRulesFile(t, filepath.Join(outside, ".rules"), "*.tmp\n")

	linkPath := filepath.Join(root, "linked")
	if err := os.Symlink(outside, linkPath); err != nil {
		t.Skipf("symlink not available: %v", err)
	}

	p, err := NewProvider(root, ProviderOptions{
		RulesFileName:            ".rules",
		EnableSymlinkEscapeCheck: true,
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionInclude,
		},
	})
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	_, err = p.Decide("linked/file.tmp", false)
	if !errors.Is(err, ErrRulesPathOutsideRoot) {
		t.Fatalf("Decide err=%v, want ErrRulesPathOutsideRoot", err)
	}
}

// writeRulesFile creates a rules file for provider tests.
func writeRulesFile(t *testing.T, path string, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatalf("MkdirAll(%s): %v", filepath.Dir(path), err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", path, err)
	}
}
