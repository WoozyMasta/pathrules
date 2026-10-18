// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"unicode/utf8"
)

// defaultRulesFileName is the rules file name used when none is configured.
const defaultRulesFileName = ".pathrules"

// ProviderOptions configures recursive rules provider behavior.
type ProviderOptions struct {
	// RulesFileName is the rules file loaded in each directory in the path chain.
	// Empty value defaults to ".pathrules".
	RulesFileName string `json:"rules_file_name,omitempty" yaml:"rules_file_name,omitempty"`

	// BaseRules are in-memory rules evaluated before directory-loaded rules.
	BaseRules []Rule `json:"base_rules,omitempty" yaml:"base_rules,omitempty"`

	// ParseOptions controls how each directory's rules file is parsed.
	ParseOptions ParseOptions `json:"parse_options" yaml:"parse_options"`

	// MatcherOptions controls rule matching behavior for all compiled matchers.
	MatcherOptions MatcherOptions `json:"matcher_options" yaml:"matcher_options"`

	// EnableSymlinkEscapeCheck enables resolved-path validation to block
	// symlink/junction escapes outside provider root.
	// Default is false for lower cold-path overhead.
	EnableSymlinkEscapeCheck bool `json:"enable_symlink_escape_check,omitempty" yaml:"enable_symlink_escape_check,omitempty"`
}

// DirEntry is one directory entry input for Provider batch APIs.
type DirEntry struct {
	// Name is one entry name relative to target directory (without path separators).
	Name string `json:"name" yaml:"name"`

	// IsDir reports whether entry path is a directory.
	IsDir bool `json:"is_dir,omitempty" yaml:"is_dir,omitempty"`
}

// Provider loads rules files along path hierarchy and evaluates final decisions.
type Provider struct {
	// baseMatcher evaluates global in-memory rules before directory rules.
	baseMatcher *Matcher
	// cache stores directory-local compiled matcher by relative directory path.
	cache map[string]*cachedDirMatcher
	// root is absolute provider root directory path.
	root string
	// resolvedRoot is provider root with symlinks/junctions resolved when possible.
	resolvedRoot string
	// rulesFileName is per-directory rules file name.
	rulesFileName string
	// parseOptions are shared, pre-validated rules-file parsing options.
	parseOptions ParseOptions
	// mu guards cache access.
	mu sync.Mutex
	// matcherOptions are shared compilation and decision options.
	matcherOptions MatcherOptions
	// enableSymlinkEscapeCheck enables resolved-path root boundary validation.
	enableSymlinkEscapeCheck bool
}

// cachedDirMatcher stores one directory rules matcher or a cached load error.
type cachedDirMatcher struct {
	// matcher is nil when directory has no rules file.
	matcher *Matcher
	// err stores parse/compile error for deterministic repeated calls.
	err error
	// loading reports whether matcher is currently being loaded by another goroutine.
	loading bool
	// wg coordinates concurrent waiters for one load attempt.
	wg sync.WaitGroup
}

// providerDirMatcher is one prepared directory-level matcher with prefix.
type providerDirMatcher struct {
	// matcher evaluates rules loaded from one directory.
	matcher *Matcher
	// prefix is relative directory prefix used for candidate trimming.
	prefix string
}

// NewProvider creates a recursive rules provider rooted at rootDir.
func NewProvider(rootDir string, opts ProviderOptions) (*Provider, error) {
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return nil, fmt.Errorf("abs root: %w", err)
	}

	resolvedRoot := absRoot
	if opts.EnableSymlinkEscapeCheck {
		resolvedRoot, err = resolvePathOrAbs(absRoot)
		if err != nil {
			return nil, fmt.Errorf("resolve root: %w", err)
		}
	}

	opts.MatcherOptions.applyDefaults()

	if !opts.MatcherOptions.DefaultAction.valid() {
		return nil, fmt.Errorf(
			"%w: unsupported default action %d",
			ErrInvalidMatcherOptions,
			opts.MatcherOptions.DefaultAction,
		)
	}

	opts.ParseOptions.applyDefaults()

	if err := opts.ParseOptions.validate(); err != nil {
		return nil, err
	}

	var baseMatcher *Matcher

	if len(opts.BaseRules) > 0 {
		baseMatcher, err = NewMatcher(opts.BaseRules, opts.MatcherOptions)
		if err != nil {
			return nil, fmt.Errorf("compile base rules: %w", err)
		}
	}

	rulesFileName, err := cleanRulesFileName(opts.RulesFileName)
	if err != nil {
		return nil, err
	}

	return &Provider{
		root:                     absRoot,
		resolvedRoot:             resolvedRoot,
		rulesFileName:            rulesFileName,
		matcherOptions:           opts.MatcherOptions,
		parseOptions:             opts.ParseOptions,
		baseMatcher:              baseMatcher,
		enableSymlinkEscapeCheck: opts.EnableSymlinkEscapeCheck,
		cache:                    make(map[string]*cachedDirMatcher),
	}, nil
}

// Decide returns final include/exclude decision for a path relative to provider root.
//
// Decision order:
//  1. BaseRules matcher.
//  2. Rules files from root to deepest containing directory.
//
// Last matched rule wins.
func (p *Provider) Decide(relPath string, isDir bool) (MatchResult, error) {
	if p == nil {
		return MatchResult{}, ErrNilProvider
	}

	normalized, err := cleanRelPath(relPath)
	if err != nil {
		return MatchResult{}, err
	}

	matchPath := normalized
	if p.matcherOptions.CaseInsensitive {
		matchPath = asciiLower(normalized)
	}

	res := MatchResult{
		RuleIndex: -1,
		Action:    p.matcherOptions.DefaultAction,
		Source:    SourceNone,
	}

	if p.baseMatcher != nil {
		baseRes := p.baseMatcher.decideFolded(matchPath, isDir)
		if baseRes.Matched() {
			baseRes.Source = SourceBase
			res = baseRes
		}
	}

	relDir := pathDir(normalized)
	if err := p.applyDirMatcherDecision("", normalized, matchPath, isDir, &res); err != nil {
		return MatchResult{}, err
	}

	if relDir != "" {
		for i := 0; i < len(relDir); i++ {
			if relDir[i] != '/' {
				continue
			}

			if err := p.applyDirMatcherDecision(relDir[:i], normalized, matchPath, isDir, &res); err != nil {
				return MatchResult{}, err
			}
		}

		if err := p.applyDirMatcherDecision(relDir, normalized, matchPath, isDir, &res); err != nil {
			return MatchResult{}, err
		}
	}

	return res, nil
}

// DecideInDir returns decisions for multiple entries from one directory.
//
// The same directory matcher chain is loaded once and reused for every entry.
func (p *Provider) DecideInDir(relDir string, entries []DirEntry) ([]MatchResult, error) {
	if p == nil {
		return nil, ErrNilProvider
	}

	normalizedDir, err := cleanRelDir(relDir)
	if err != nil {
		return nil, err
	}

	entryNames := make([]string, len(entries))
	for i := range entries {
		entryName, err := cleanEntryName(entries[i].Name)
		if err != nil {
			return nil, fmt.Errorf("entry %d (%q): %w", i, entries[i].Name, err)
		}

		entryNames[i] = entryName
	}

	if len(entries) == 0 {
		return []MatchResult{}, nil
	}

	matchDir := normalizedDir
	if p.matcherOptions.CaseInsensitive {
		matchDir = asciiLower(normalizedDir)
	}

	dirMatchers, err := p.prepareProviderDirMatchers(normalizedDir)
	if err != nil {
		return nil, err
	}

	results := make([]MatchResult, len(entries))
	for i := range entries {
		entryName := entryNames[i]

		fullPath := entryName
		matchPath := entryName

		if normalizedDir != "" {
			fullPath = normalizedDir + "/" + entryName
			matchPath = matchDir + "/" + entryName
		}

		if p.matcherOptions.CaseInsensitive {
			matchPath = asciiLower(matchPath)
		}

		res := MatchResult{
			RuleIndex: -1,
			Action:    p.matcherOptions.DefaultAction,
			Source:    SourceNone,
		}

		if p.baseMatcher != nil {
			baseRes := p.baseMatcher.decideFolded(matchPath, entries[i].IsDir)
			if baseRes.Matched() {
				baseRes.Source = SourceBase
				res = baseRes
			}
		}

		p.applyPreparedDirMatchers(dirMatchers, fullPath, matchPath, entries[i].IsDir, &res)

		results[i] = res
	}

	return results, nil
}

// Included reports whether path is included by provider decision.
func (p *Provider) Included(relPath string, isDir bool) (bool, error) {
	res, err := p.Decide(relPath, isDir)
	if err != nil {
		return false, err
	}

	return res.Included(), nil
}

// Excluded reports whether path is excluded by provider decision.
func (p *Provider) Excluded(relPath string, isDir bool) (bool, error) {
	res, err := p.Decide(relPath, isDir)
	if err != nil {
		return false, err
	}

	return res.Excluded(), nil
}

// IncludedInDir reports include decisions for multiple entries from one directory.
func (p *Provider) IncludedInDir(relDir string, entries []DirEntry) ([]bool, error) {
	results, err := p.DecideInDir(relDir, entries)
	if err != nil {
		return nil, err
	}

	included := make([]bool, len(results))
	for i := range results {
		included[i] = results[i].Included()
	}

	return included, nil
}

// ExcludedInDir reports exclude decisions for multiple entries from one directory.
func (p *Provider) ExcludedInDir(relDir string, entries []DirEntry) ([]bool, error) {
	results, err := p.DecideInDir(relDir, entries)
	if err != nil {
		return nil, err
	}

	excluded := make([]bool, len(results))
	for i := range results {
		excluded[i] = results[i].Excluded()
	}

	return excluded, nil
}

// loadDirMatcher returns cached or newly loaded matcher for one relative directory.
func (p *Provider) loadDirMatcher(relDir string) (*Matcher, error) {
	p.mu.Lock()

	cached, ok := p.cache[relDir]
	if ok {
		loading := cached.loading
		p.mu.Unlock()

		if loading {
			cached.wg.Wait()
		}

		return unwrapCachedDirMatcher(cached)
	}

	cached = &cachedDirMatcher{
		loading: true,
	}
	cached.wg.Add(1)

	p.cache[relDir] = cached
	p.mu.Unlock()

	matcher, loadErr := p.loadAndCompileDirMatcher(relDir)

	p.mu.Lock()

	cached.matcher = matcher
	cached.err = loadErr
	cached.loading = false
	cached.wg.Done()
	p.mu.Unlock()

	return matcher, loadErr
}

// loadAndCompileDirMatcher loads and compiles one directory rules file.
func (p *Provider) loadAndCompileDirMatcher(relDir string) (*Matcher, error) {
	if !p.enableSymlinkEscapeCheck {
		fullDir := filepath.Join(p.root, filepath.FromSlash(relDir))
		rulesPath := filepath.Join(fullDir, p.rulesFileName)

		file, err := os.Open(rulesPath)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil, nil
			}

			return nil, fmt.Errorf("read %s: %w", rulesPath, err)
		}

		rules, err := ParseRules(file, p.parseOptions)
		_ = file.Close()

		if err != nil {
			return nil, fmt.Errorf("parse %s: %w", rulesPath, err)
		}

		matcher, err := NewMatcher(rules, p.matcherOptions)
		if err != nil {
			return nil, fmt.Errorf("compile %s: %w", rulesPath, err)
		}

		return matcher, nil
	}

	rulesPath, found, err := p.resolveAndValidateRulesPath(relDir)
	if err != nil {
		return nil, err
	}

	if !found {
		return nil, nil
	}

	file, err := os.Open(rulesPath)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", rulesPath, err)
	}

	defer func() { _ = file.Close() }()

	rules, err := ParseRules(file, p.parseOptions)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", rulesPath, err)
	}

	matcher, err := NewMatcher(rules, p.matcherOptions)
	if err != nil {
		return nil, fmt.Errorf("compile %s: %w", rulesPath, err)
	}

	return matcher, nil
}

// resolveAndValidateRulesPath resolves one rules file path and ensures it stays under provider root.
func (p *Provider) resolveAndValidateRulesPath(relDir string) (string, bool, error) {
	fullDir := filepath.Join(p.root, filepath.FromSlash(relDir))
	rulesPath := filepath.Join(fullDir, p.rulesFileName)

	_, err := os.Lstat(rulesPath)
	if err != nil {
		if os.IsNotExist(err) {
			return "", false, nil
		}

		return "", false, fmt.Errorf("stat %s: %w", rulesPath, err)
	}

	resolvedRulesPath, err := resolvePathOrAbs(rulesPath)
	if err != nil {
		return "", false, fmt.Errorf("resolve %s: %w", rulesPath, err)
	}

	if !isPathWithinRoot(p.resolvedRoot, resolvedRulesPath) {
		return "", false, fmt.Errorf("%w: %s", ErrRulesPathOutsideRoot, rulesPath)
	}

	return rulesPath, true, nil
}

// prepareProviderDirMatchers loads and prepares directory-level matchers for one directory.
func (p *Provider) prepareProviderDirMatchers(relDir string) ([]providerDirMatcher, error) {
	matchers := make([]providerDirMatcher, 0, strings.Count(relDir, "/")+2)

	if matcher, err := p.loadDirMatcher(""); err != nil {
		return nil, err
	} else if matcher != nil {
		matchers = append(matchers, providerDirMatcher{
			matcher: matcher,
			prefix:  "",
		})
	}

	if relDir == "" {
		return matchers, nil
	}

	for i := 0; i < len(relDir); i++ {
		if relDir[i] != '/' {
			continue
		}

		rel := relDir[:i]

		matcher, err := p.loadDirMatcher(rel)
		if err != nil {
			return nil, err
		}

		if matcher == nil {
			continue
		}

		matchers = append(matchers, providerDirMatcher{
			matcher: matcher,
			prefix:  rel,
		})
	}

	matcher, err := p.loadDirMatcher(relDir)
	if err != nil {
		return nil, err
	}

	if matcher != nil {
		matchers = append(matchers, providerDirMatcher{
			matcher: matcher,
			prefix:  relDir,
		})
	}

	return matchers, nil
}

// applyDirMatcherDecision evaluates one directory-level matcher and updates final result.
func (p *Provider) applyDirMatcherDecision(
	rel string,
	normalized string,
	matchPath string,
	isDir bool,
	res *MatchResult,
) error {
	matcher, err := p.loadDirMatcher(rel)
	if err != nil {
		return err
	}

	if matcher == nil {
		return nil
	}

	candidate := matchPath

	if rel != "" {
		// Rules from "dir/.pathrules" apply to paths under that directory, not to the
		// directory path itself when it is being evaluated as a directory entry.
		if normalized == rel {
			return nil
		}

		prefix := matchPath[:len(rel)] + "/"
		if !strings.HasPrefix(candidate, prefix) {
			return nil
		}

		candidate = candidate[len(prefix):]
	}

	decision := matcher.decideFolded(candidate, isDir)
	if !decision.Matched() {
		return nil
	}

	decision.Source = SourceFile
	decision.RulesFile = rulesFileName(rel, p.rulesFileName)
	*res = decision

	return nil
}

// applyPreparedDirMatchers evaluates prepared directory matchers and updates result.
func (p *Provider) applyPreparedDirMatchers(
	matchers []providerDirMatcher,
	normalized string,
	matchPath string,
	isDir bool,
	res *MatchResult,
) {
	for i := range matchers {
		candidate := matchPath

		if matchers[i].prefix != "" {
			// Rules from "dir/.pathrules" apply to paths under that directory, not to the
			// directory path itself when it is being evaluated as a directory entry.
			if normalized == matchers[i].prefix {
				continue
			}

			prefix := matchPath[:len(matchers[i].prefix)] + "/"
			if !strings.HasPrefix(candidate, prefix) {
				continue
			}

			candidate = candidate[len(prefix):]
		}

		decision := matchers[i].matcher.decideFolded(candidate, isDir)
		if !decision.Matched() {
			continue
		}

		decision.Source = SourceFile
		decision.RulesFile = rulesFileName(matchers[i].prefix, p.rulesFileName)
		*res = decision
	}
}

// rulesFileName returns the slash-separated provider-relative rules filename.
func rulesFileName(directory string, fileName string) string {
	if directory == "" {
		return fileName
	}

	return path.Join(directory, fileName)
}

// unwrapCachedDirMatcher unwraps cached directory matcher entry.
func unwrapCachedDirMatcher(entry *cachedDirMatcher) (*Matcher, error) {
	if entry == nil {
		return nil, nil
	}

	if entry.err != nil {
		return nil, entry.err
	}

	return entry.matcher, nil
}

// cleanRulesFileName validates and normalizes provider rules file name.
func cleanRulesFileName(raw string) (string, error) {
	name := raw
	if name == "" {
		name = defaultRulesFileName
	}

	if !utf8.ValidString(name) || strings.IndexByte(name, 0) >= 0 || filepath.IsAbs(name) ||
		strings.ContainsAny(name, `/\\:`) {
		return "", ErrInvalidRulesFileName
	}

	if name == "." || name == ".." {
		return "", ErrInvalidRulesFileName
	}

	return name, nil
}

// cleanRelDir normalizes and validates provider-relative directory path.
func cleanRelDir(raw string) (string, error) {
	if raw == "" || raw == "." {
		return "", nil
	}

	return cleanRelPath(raw)
}

// cleanEntryName normalizes and validates one directory entry name.
func cleanEntryName(raw string) (string, error) {
	if raw == "" || !utf8.ValidString(raw) || strings.IndexByte(raw, 0) >= 0 {
		return "", ErrInvalidEntryName
	}

	if filepath.IsAbs(raw) || strings.ContainsAny(raw, `/\\:`) || raw == "." || raw == ".." {
		return "", ErrInvalidEntryName
	}

	return raw, nil
}

// resolvePathOrAbs resolves symlinks/junctions and falls back to absolute path for non-link paths.
func resolvePathOrAbs(path string) (string, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved, nil
	}

	abs, absErr := filepath.Abs(path)
	if absErr != nil {
		return "", absErr
	}

	if os.IsNotExist(err) {
		return abs, nil
	}

	return "", err
}

// isPathWithinRoot reports whether target path is inside root path.
func isPathWithinRoot(root string, target string) bool {
	rel, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}

	if rel == "." {
		return true
	}

	if rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return false
	}

	return true
}

// cleanRelPath normalizes and validates one provider-relative path.
func cleanRelPath(raw string) (string, error) {
	if raw == "" || !utf8.ValidString(raw) || strings.IndexByte(raw, 0) >= 0 || !fs.ValidPath(raw) || raw == "." {
		return "", ErrPathOutsideRoot
	}

	if strings.ContainsAny(raw, `\\:`) {
		return "", ErrPathOutsideRoot
	}

	return raw, nil
}

// pathDir returns slash-separated directory part for a relative path.
func pathDir(relPath string) string {
	if i := strings.LastIndexByte(relPath, '/'); i >= 0 {
		return relPath[:i]
	}

	return ""
}
