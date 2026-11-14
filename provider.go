// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"
	"sync"
)

// defaultRulesFileName is the rules file name used when none is configured.
const defaultRulesFileName = ".pathrules"

// ProviderOptions configures recursive rules provider behavior.
type ProviderOptions struct {
	// RulesFileName is the virtual file name loaded in each directory.
	// Empty value defaults to ".pathrules".
	RulesFileName string `json:"rules_file_name,omitempty" yaml:"rules_file_name,omitempty"`

	// BaseRules are evaluated after directory rules.
	BaseRules []Rule `json:"base_rules,omitempty" yaml:"base_rules,omitempty"`

	// OverrideRules are evaluated before directory rules.
	OverrideRules []Rule `json:"override_rules,omitempty" yaml:"override_rules,omitempty"`

	// ParseOptions controls how directory rules files are parsed.
	ParseOptions ParseOptions `json:"parse_options" yaml:"parse_options"`

	// MatcherOptions controls matching behavior for every policy layer.
	MatcherOptions MatcherOptions `json:"matcher_options" yaml:"matcher_options"`
}

// DirEntry is one directory entry input for Provider batch decisions.
type DirEntry struct {
	// Name is one entry name relative to the target directory.
	Name string `json:"name" yaml:"name"`

	// IsDir reports whether the entry is a directory.
	IsDir bool `json:"is_dir,omitempty" yaml:"is_dir,omitempty"`
}

// Provider applies cached rules from an io/fs backend as a path filter.
// It is not an authorization or filesystem-containment boundary. The Provider
// does not own or close the filesystem; concurrent calls require a backend
// that supports concurrent operations. Successful files, missing files, and
// errors are cached for its lifetime. Create a new Provider to reload rules.
// os.DirFS can follow symlinks outside its root; choose a confined backend if
// filesystem containment matters. A valid virtual path is not a safe native
// extraction path.
type Provider struct {
	fsys            fs.FS                        // fsys supplies virtual rules-file paths.
	baseMatcher     *Matcher                     // baseMatcher evaluates root-scoped fallback rules.
	overrideMatcher *Matcher                     // overrideMatcher evaluates the highest-priority root-scoped rules.
	cache           map[string]*cachedDirMatcher // cache stores completed and in-flight directory loads by original key.
	rulesFileName   string                       // rulesFileName is the per-directory virtual filename.
	parseOptions    ParseOptions                 // parseOptions are the validated options used for rules files.
	mu              sync.Mutex                   // mu guards cache access.
	matcherOptions  MatcherOptions               // matcherOptions are shared by every compiled policy layer.
}

// DirMatcher is an immutable policy prepared for entries in one directory.
// Decisions perform no filesystem access and may outlive the Provider and its
// filesystem because all applicable rules were loaded during preparation.
type DirMatcher struct {
	relDir          string               // relDir is the original root-relative directory prefix.
	baseMatcher     *Matcher             // baseMatcher evaluates root-scoped fallback rules.
	overrideMatcher *Matcher             // overrideMatcher evaluates the highest-priority root-scoped rules.
	dirMatchers     []providerDirMatcher // dirMatchers holds immutable source matchers in root-to-leaf order.
	matcherOptions  MatcherOptions       // matcherOptions determine the effective default and candidate folding.
	needsRootPath   bool                 // needsRootPath identifies policies with root-relative rules.
}

// cachedDirMatcher publishes one immutable load result to concurrent callers.
type cachedDirMatcher struct {
	err       error          // err is cached with the load result.
	matcher   *Matcher       // matcher is nil when the file was absent or loading failed.
	rulesFile string         // rulesFile is the loaded source path, or empty when the file was absent.
	wg        sync.WaitGroup // wg publishes the load result to callers that arrived while it was loading.
	loading   bool           // loading identifies the caller currently filling this cache entry.
}

// providerDirMatcher evaluates rules loaded from one directory.
type providerDirMatcher struct {
	matcher   *Matcher // matcher evaluates rules loaded from one directory.
	rulesFile string   // rulesFile is the root-relative source filename.
	prefixLen int      // prefixLen is the byte length of the original directory prefix.
}

// NewProvider creates a Provider backed by fsys. The Provider does not close
// fsys; callers must keep it available while rules are being loaded.
func NewProvider(fsys fs.FS, opts ProviderOptions) (*Provider, error) {
	if fsys == nil {
		return nil, fmt.Errorf("filesystem: %w", ErrInvalidProviderOptions)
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

	rulesFileName, err := cleanRulesFileName(opts.RulesFileName)
	if err != nil {
		return nil, err
	}

	baseMatcher, err := compileProviderRules(
		opts.BaseRules, opts.MatcherOptions, "base rules",
	)
	if err != nil {
		return nil, err
	}

	overrideMatcher, err := compileProviderRules(
		opts.OverrideRules, opts.MatcherOptions, "override rules",
	)
	if err != nil {
		return nil, err
	}

	return &Provider{
		fsys:            fsys,
		baseMatcher:     baseMatcher,
		overrideMatcher: overrideMatcher,
		rulesFileName:   rulesFileName,
		parseOptions:    opts.ParseOptions,
		matcherOptions:  opts.MatcherOptions,
		cache:           make(map[string]*cachedDirMatcher),
	}, nil
}

// Decide returns the decision for a canonical path relative to the FS root.
func (p *Provider) Decide(candidate string, isDir bool) (MatchResult, error) {
	if err := validateCandidate(candidate); err != nil {
		return MatchResult{}, err
	}

	directory := ""
	if separator := strings.LastIndexByte(candidate, '/'); separator >= 0 {
		directory = candidate[:separator]
	}

	// Keep common and benchmarked deep chains on the stack.
	var inlineMatchers [32]providerDirMatcher

	dirMatchers, err := p.prepareProviderDirMatchers(directory, inlineMatchers[:0])
	if err != nil {
		return MatchResult{}, err
	}

	return evaluateProvider(
		p.baseMatcher,
		p.overrideMatcher,
		p.matcherOptions,
		dirMatchers,
		candidate,
		isDir,
	), nil
}

// Included reports whether candidate is included by the provider policy.
func (p *Provider) Included(candidate string, isDir bool) (bool, error) {
	result, err := p.Decide(candidate, isDir)
	if err != nil {
		return false, err
	}

	return result.Included(), nil
}

// Excluded reports whether candidate is excluded by the provider policy.
func (p *Provider) Excluded(candidate string, isDir bool) (bool, error) {
	result, err := p.Decide(candidate, isDir)
	if err != nil {
		return false, err
	}

	return result.Excluded(), nil
}

// ForDir prepares all policy sources applicable to entries inside relDir.
// The path "." selects the filesystem root. The returned matcher performs no
// further filesystem operations.
func (p *Provider) ForDir(relDir string) (*DirMatcher, error) {
	normalized, err := cleanRelDir(relDir)
	if err != nil {
		return nil, err
	}

	return p.forDirValidated(normalized)
}

// Decide returns the decision for one entry name in the prepared directory.
// Name must be a single valid virtual path component.
func (m *DirMatcher) Decide(name string, isDir bool) (MatchResult, error) {
	if err := validateEntryName(name); err != nil {
		return MatchResult{}, err
	}

	return evaluateProviderEntry(
		m.baseMatcher,
		m.overrideMatcher,
		m.matcherOptions,
		m.dirMatchers,
		m.relDir,
		name,
		isDir,
		m.needsRootPath,
	), nil
}

// Included reports whether the entry is included by the prepared policy.
func (m *DirMatcher) Included(name string, isDir bool) (bool, error) {
	result, err := m.Decide(name, isDir)
	if err != nil {
		return false, err
	}

	return result.Included(), nil
}

// Excluded reports whether the entry is excluded by the prepared policy.
func (m *DirMatcher) Excluded(name string, isDir bool) (bool, error) {
	result, err := m.Decide(name, isDir)
	if err != nil {
		return false, err
	}

	return result.Excluded(), nil
}

// DecideInDir returns decisions for entries in relDir without partial results.
func (p *Provider) DecideInDir(relDir string, entries []DirEntry) ([]MatchResult, error) {
	normalized, err := cleanRelDir(relDir)
	if err != nil {
		return nil, err
	}

	for i := range entries {
		if err := validateEntryName(entries[i].Name); err != nil {
			return nil, fmt.Errorf("entry %d (%q): %w", i, entries[i].Name, err)
		}
	}

	if len(entries) == 0 {
		return []MatchResult{}, nil
	}

	prepared, err := p.forDirValidated(normalized)
	if err != nil {
		return nil, err
	}

	results := make([]MatchResult, len(entries))
	for i := range entries {
		results[i] = evaluateProviderEntry(
			prepared.baseMatcher,
			prepared.overrideMatcher,
			prepared.matcherOptions,
			prepared.dirMatchers,
			normalized,
			entries[i].Name,
			entries[i].IsDir,
			prepared.needsRootPath,
		)
	}

	return results, nil
}

// forDirValidated prepares a directory after its public boundary validation.
func (p *Provider) forDirValidated(normalized string) (*DirMatcher, error) {
	dirMatchers, err := p.prepareProviderDirMatchers(normalized, nil)
	if err != nil {
		return nil, err
	}

	return &DirMatcher{
		relDir:          normalized,
		baseMatcher:     p.baseMatcher,
		overrideMatcher: p.overrideMatcher,
		dirMatchers:     dirMatchers,
		matcherOptions:  p.matcherOptions,
		needsRootPath:   providerNeedsRootPath(p.baseMatcher, p.overrideMatcher, dirMatchers, normalized),
	}, nil
}

// prepareProviderDirMatchers loads applicable rule files from root to dir.
func (p *Provider) prepareProviderDirMatchers(
	dir string,
	storage []providerDirMatcher,
) ([]providerDirMatcher, error) {
	matchers := storage
	if matchers == nil {
		matchers = make([]providerDirMatcher, 0, strings.Count(dir, "/")+2)
	}

	var err error

	matchers, err = p.appendProviderDirMatcher(matchers, "")
	if err != nil {
		return nil, err
	}

	for i := 0; i < len(dir); i++ {
		if dir[i] != '/' {
			continue
		}

		matchers, err = p.appendProviderDirMatcher(matchers, dir[:i])
		if err != nil {
			return nil, err
		}
	}

	if dir != "" {
		matchers, err = p.appendProviderDirMatcher(matchers, dir)
		if err != nil {
			return nil, err
		}
	}

	return matchers, nil
}

// appendProviderDirMatcher loads one source into a prepared chain when present.
func (p *Provider) appendProviderDirMatcher(
	matchers []providerDirMatcher,
	directory string,
) ([]providerDirMatcher, error) {
	matcher, sourcePath, err := p.loadDirMatcher(directory)
	if err != nil {
		return nil, err
	}

	if matcher == nil {
		return matchers, nil
	}

	matchers = append(matchers, providerDirMatcher{
		matcher:   matcher,
		prefixLen: len(directory),
		rulesFile: sourcePath,
	})

	return matchers, nil
}

// loadDirMatcher returns the cached rules matcher for one original directory key.
func (p *Provider) loadDirMatcher(directory string) (*Matcher, string, error) {
	p.mu.Lock()

	if cached, ok := p.cache[directory]; ok {
		loading := cached.loading
		p.mu.Unlock()

		if loading {
			cached.wg.Wait()
		}

		return cached.matcher, cached.rulesFile, cached.err
	}

	cached := &cachedDirMatcher{loading: true}
	cached.wg.Add(1)

	p.cache[directory] = cached
	p.mu.Unlock()

	// Keep filesystem work outside the lock so unrelated directory keys load concurrently.
	matcher, rulesFile, err := p.loadAndCompileDirMatcher(directory)

	p.mu.Lock()

	cached.matcher = matcher
	cached.rulesFile = rulesFile
	cached.err = err
	cached.loading = false
	cached.wg.Done()
	p.mu.Unlock()

	return matcher, rulesFile, err
}

// loadAndCompileDirMatcher reads and compiles a rules file for one directory.
func (p *Provider) loadAndCompileDirMatcher(directory string) (*Matcher, string, error) {
	rulesFile := rulesFileName(directory, p.rulesFileName)

	file, err := p.fsys.Open(rulesFile)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, "", nil
		}

		return nil, "", fmt.Errorf("open rules file %q: %w", rulesFile, err)
	}

	defer func() { _ = file.Close() }()

	rules, err := ParseRules(file, p.parseOptions)
	if err != nil {
		return nil, "", fmt.Errorf("parse rules file %q: %w", rulesFile, err)
	}

	matcher, err := NewMatcher(rules, p.matcherOptions)
	if err != nil {
		return nil, "", fmt.Errorf("compile rules file %q: %w", rulesFile, err)
	}

	return matcher, rulesFile, nil
}

// evaluateProvider applies policy priority to already prepared sources.
func evaluateProvider(
	baseMatcher *Matcher,
	overrideMatcher *Matcher,
	options MatcherOptions,
	dirMatchers []providerDirMatcher,
	candidate string,
	isDir bool,
) MatchResult {
	matchPath := candidate
	if options.CaseInsensitive {
		matchPath = asciiLower(candidate)
	}

	return evaluateProviderCandidate(
		baseMatcher, overrideMatcher, options, dirMatchers, matchPath, 0, isDir,
	)
}

// evaluateProviderEntry avoids assembling a root-relative path for leaf-only policies.
func evaluateProviderEntry(
	baseMatcher *Matcher,
	overrideMatcher *Matcher,
	options MatcherOptions,
	dirMatchers []providerDirMatcher,
	relDir string,
	name string,
	isDir bool,
	needsRootPath bool,
) MatchResult {
	candidate := name
	candidateBase := len(relDir) + 1

	if relDir == "" {
		candidateBase = 0
	} else if needsRootPath {
		candidate = relDir + "/" + name
		candidateBase = 0
	}

	if options.CaseInsensitive {
		candidate = asciiLower(candidate)
	}

	return evaluateProviderCandidate(
		baseMatcher, overrideMatcher, options, dirMatchers, candidate, candidateBase, isDir,
	)
}

// providerNeedsRootPath reports whether prepared policies include non-leaf rules.
func providerNeedsRootPath(
	baseMatcher *Matcher,
	overrideMatcher *Matcher,
	dirMatchers []providerDirMatcher,
	relDir string,
) bool {
	if baseMatcher != nil || overrideMatcher != nil {
		return true
	}

	for i := range dirMatchers {
		if dirMatchers[i].prefixLen != len(relDir) {
			return true
		}
	}

	return false
}

// evaluateProviderCandidate applies source priority to an already folded path view.
func evaluateProviderCandidate(
	baseMatcher *Matcher,
	overrideMatcher *Matcher,
	options MatcherOptions,
	dirMatchers []providerDirMatcher,
	candidate string,
	candidateBase int,
	isDir bool,
) MatchResult {
	if overrideMatcher != nil {
		if result, matched := evaluateProviderMatcher(
			overrideMatcher, candidate, isDir, SourceOverride, "",
		); matched {
			return result
		}
	}

	//nolint:modernize // Explicit indexing avoids iterator overhead in the measured hot path.
	for i := len(dirMatchers) - 1; i >= 0; i-- {
		current := dirMatchers[i]
		localPath := candidate

		if current.prefixLen > 0 {
			localStart := current.prefixLen + 1 - candidateBase
			localPath = candidate[localStart:]
		}

		if result, matched := evaluateProviderMatcher(
			current.matcher, localPath, isDir, SourceFile, current.rulesFile,
		); matched {
			return result
		}
	}

	if baseMatcher != nil {
		if result, matched := evaluateProviderMatcher(
			baseMatcher, candidate, isDir, SourceBase, "",
		); matched {
			return result
		}
	}

	return MatchResult{
		RuleIndex: -1,
		Action:    options.DefaultAction,
		Source:    SourceNone,
	}
}

// evaluateProviderMatcher returns a result only when a concrete rule matched.
func evaluateProviderMatcher(
	matcher *Matcher,
	candidate string,
	isDir bool,
	source RuleSource,
	rulesFile string,
) (MatchResult, bool) {
	if matcher == nil {
		return MatchResult{}, false
	}

	result := matcher.decideFolded(candidate, isDir)
	if !result.Matched() {
		return MatchResult{}, false
	}

	result.Source = source
	result.RulesFile = rulesFile

	return result, true
}

// compileProviderRules compiles one root-scoped provider policy layer.
func compileProviderRules(rules []Rule, options MatcherOptions, label string) (*Matcher, error) {
	if len(rules) == 0 {
		return nil, nil
	}

	matcher, err := NewMatcher(rules, options)
	if err != nil {
		return nil, fmt.Errorf("compile %s: %w", label, err)
	}

	return matcher, nil
}

// cleanRulesFileName validates one virtual filename.
func cleanRulesFileName(raw string) (string, error) {
	name := raw
	if name == "" {
		name = defaultRulesFileName
	}

	if strings.IndexByte(name, 0) >= 0 ||
		!fs.ValidPath(name) ||
		name == "." ||
		name == ".." ||
		strings.ContainsRune(name, '/') {
		return "", ErrInvalidRulesFileName
	}

	return name, nil
}

// cleanRelDir validates a directory context, mapping root spelling to the empty prefix.
func cleanRelDir(raw string) (string, error) {
	if raw == "." {
		return "", nil
	}

	if err := validateCandidate(raw); err != nil {
		return "", err
	}

	return raw, nil
}

// validateEntryName validates a single directory entry component.
func validateEntryName(name string) error {
	if name == "." ||
		name == ".." ||
		!fs.ValidPath(name) ||
		strings.ContainsRune(name, '/') ||
		strings.IndexByte(name, 0) >= 0 {
		return ErrInvalidEntryName
	}

	return nil
}

// rulesFileName returns the slash-separated root-relative rules file path.
func rulesFileName(directory string, fileName string) string {
	if directory == "" {
		return fileName
	}

	return path.Join(directory, fileName)
}
