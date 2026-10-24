// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"testing/fstest"
	"time"
)

// countingFS records opens and injects deterministic backend failures.
type countingFS struct {
	fsys        fs.FS            // fsys is the backing filesystem.
	openErrors  map[string]error // openErrors are returned before delegating an open.
	readErrors  map[string]error // readErrors are returned by wrapped files after successful opens.
	blockOn     string           // blockOn names the open paused for the concurrency test.
	started     chan struct{}    // started signals that the blocked open began.
	release     chan struct{}    // release allows the blocked open to continue.
	rejectOpens atomic.Bool      // rejectOpens makes opens fail after preparation.
	mu          sync.Mutex       // mu guards opens.
	opens       map[string]int   // opens counts opens by original virtual path.
	closed      atomic.Int32     // closed counts files closed by the Provider.
}

// trackingFile records closure while preserving underlying file behavior.
type trackingFile struct {
	fs.File               // File is the filesystem file being wrapped.
	closed  *atomic.Int32 // closed counts Close calls.
}

// failingReadFile injects a read error and tracks closure.
type failingReadFile struct {
	fs.File               // File is the filesystem file being wrapped.
	err     error         // err is returned by Read.
	closed  *atomic.Int32 // closed counts Close calls.
}

// TestProviderPriorityAndProvenance verifies policy order and source metadata.
func TestProviderPriorityAndProvenance(t *testing.T) {
	t.Parallel()

	provider := newMapProvider(t, fstest.MapFS{
		".rules":       &fstest.MapFile{Data: []byte("*.tmp\n")},
		"a/.rules":     &fstest.MapFile{Data: []byte("!keep.tmp\n")},
		"a/b/.rules":   &fstest.MapFile{Data: []byte("*.log\n")},
		"other/.rules": &fstest.MapFile{Data: []byte("*.tmp\n")},
	}, ProviderOptions{
		RulesFileName:  ".rules",
		BaseRules:      []Rule{{Action: ActionInclude, Pattern: "*.base"}},
		OverrideRules:  []Rule{{Action: ActionInclude, Pattern: "special.tmp"}},
		ParseOptions:   ParseOptions{NegatedAction: ActionInclude},
		MatcherOptions: MatcherOptions{DefaultAction: ActionExclude},
	})

	tests := []struct {
		path      string
		action    Action
		source    RuleSource
		ruleIndex int
		rulesFile string
	}{
		{path: "special.tmp", action: ActionInclude, source: SourceOverride, ruleIndex: 0},
		{path: "asset.base", action: ActionInclude, source: SourceBase, ruleIndex: 0},
		{path: "root.tmp", action: ActionExclude, source: SourceFile, ruleIndex: 0, rulesFile: ".rules"},
		{path: "a/keep.tmp", action: ActionInclude, source: SourceFile, ruleIndex: 0, rulesFile: "a/.rules"},
		{path: "a/b/keep.tmp", action: ActionInclude, source: SourceFile, ruleIndex: 0, rulesFile: "a/.rules"},
		{path: "a/b/error.log", action: ActionExclude, source: SourceFile, ruleIndex: 0, rulesFile: "a/b/.rules"},
		{path: "other/none.bin", action: ActionExclude, source: SourceNone, ruleIndex: -1},
	}

	for _, test := range tests {
		result, err := provider.Decide(test.path, false)
		if err != nil {
			t.Fatalf("Decide(%q): %v", test.path, err)
		}

		if result.Action != test.action || result.Source != test.source ||
			result.RuleIndex != test.ruleIndex || result.RulesFile != test.rulesFile {
			t.Errorf("Decide(%q)=%+v, want %+v", test.path, result, test)
		}
	}
}

// TestProviderAnchorsEachLayerAtItsOwnRoot verifies source-local anchoring.
func TestProviderAnchorsEachLayerAtItsOwnRoot(t *testing.T) {
	t.Parallel()

	provider := newMapProvider(
		t,
		fstest.MapFS{
			".rules":   &fstest.MapFile{Data: []byte("/root.tmp\n")},
			"a/.rules": &fstest.MapFile{Data: []byte("/local.tmp\n")},
		}, ProviderOptions{
			RulesFileName:  ".rules",
			BaseRules:      []Rule{{Action: ActionInclude, Pattern: "/base.tmp"}},
			OverrideRules:  []Rule{{Action: ActionInclude, Pattern: "/override.tmp"}},
			MatcherOptions: MatcherOptions{DefaultAction: ActionExclude},
		},
	)

	for _, test := range []struct {
		path   string
		source RuleSource
	}{
		{path: "base.tmp", source: SourceBase},
		{path: "nested/base.tmp", source: SourceNone},
		{path: "override.tmp", source: SourceOverride},
		{path: "nested/override.tmp", source: SourceNone},
		{path: "root.tmp", source: SourceFile},
		{path: "nested/root.tmp", source: SourceNone},
		{path: "a/local.tmp", source: SourceFile},
		{path: "a/nested/local.tmp", source: SourceNone},
	} {
		result, err := provider.Decide(test.path, false)
		if err != nil || result.Source != test.source {
			t.Errorf("Decide(%q)=(%+v, %v), want source %s", test.path, result, err, test.source)
		}
	}
}

// TestProviderDeepChainCarriesAncestorRules verifies deep inheritance and local overrides.
func TestProviderDeepChainCarriesAncestorRules(t *testing.T) {
	t.Parallel()

	provider := newMapProvider(t, fstest.MapFS{
		".rules":       &fstest.MapFile{Data: []byte("*.tmp\n")},
		"a/.rules":     &fstest.MapFile{Data: []byte("*.bak\n")},
		"a/b/.rules":   &fstest.MapFile{Data: []byte("!keep.tmp\n")},
		"a/b/c/.rules": &fstest.MapFile{Data: []byte("*.log\n")},
	}, ProviderOptions{
		RulesFileName: ".rules",
		ParseOptions: ParseOptions{
			NegatedAction: ActionInclude,
		},
		MatcherOptions: MatcherOptions{DefaultAction: ActionInclude},
	})

	for _, test := range []struct {
		path      string
		action    Action
		rulesFile string
	}{
		{path: "a/b/c/keep.tmp", action: ActionInclude, rulesFile: "a/b/.rules"},
		{path: "a/b/c/other.tmp", action: ActionExclude, rulesFile: ".rules"},
		{path: "a/b/c/error.log", action: ActionExclude, rulesFile: "a/b/c/.rules"},
	} {
		result, err := provider.Decide(test.path, false)
		if err != nil ||
			result.Action != test.action ||
			result.Source != SourceFile ||
			result.RulesFile != test.rulesFile {
			t.Errorf(
				"Decide(%q)=(%+v, %v), want action=%s source=%q",
				test.path,
				result,
				err,
				test.action,
				test.rulesFile,
			)
		}
	}
}

// TestProviderPreparedAndBatchDecisionsAgree verifies identical complete results.
func TestProviderPreparedAndBatchDecisionsAgree(t *testing.T) {
	t.Parallel()

	provider := newMapProvider(t, fstest.MapFS{
		".rules":     &fstest.MapFile{Data: []byte("*.tmp\n")},
		"a/.rules":   &fstest.MapFile{Data: []byte("!keep.tmp\n")},
		"a/b/.rules": &fstest.MapFile{Data: []byte("*.log\n")},
	}, ProviderOptions{
		RulesFileName: ".rules",
		ParseOptions:  ParseOptions{NegatedAction: ActionInclude},
		MatcherOptions: MatcherOptions{
			DefaultAction: ActionExclude,
		},
	})

	prepared, err := provider.ForDir("a/b")
	if err != nil {
		t.Fatalf("ForDir: %v", err)
	}

	if _, err := prepared.Decide(
		"nested/file", false,
	); !errors.Is(err, ErrInvalidEntryName) {
		t.Fatalf("DirMatcher accepted a path instead of one entry: %v", err)
	}

	entries := []DirEntry{
		{Name: "keep.tmp"},
		{Name: "drop.tmp"},
		{Name: "bad.log"},
		{Name: "folder", IsDir: true},
	}

	batch, err := provider.DecideInDir("a/b", entries)
	if err != nil {
		t.Fatalf("DecideInDir: %v", err)
	}

	for i, entry := range entries {
		want, err := provider.Decide("a/b/"+entry.Name, entry.IsDir)
		if err != nil {
			t.Fatalf("Decide(%q): %v", entry.Name, err)
		}

		gotPrepared, err := prepared.Decide(entry.Name, entry.IsDir)
		if err != nil || gotPrepared != want || batch[i] != want {
			t.Errorf(
				"entry %q: prepared=(%+v, %v), batch=%+v, Decide=%+v",
				entry.Name, gotPrepared, err, batch[i], want,
			)
		}
	}

	rootBatch, err := provider.DecideInDir(".", []DirEntry{{Name: "root.tmp"}})
	if err != nil || len(rootBatch) != 1 || rootBatch[0].RulesFile != ".rules" {
		t.Fatalf("root DecideInDir=(%+v, %v)", rootBatch, err)
	}
}

// TestProviderValidatesSourceChainBeforeOverride verifies malformed sources are never hidden.
func TestProviderValidatesSourceChainBeforeOverride(t *testing.T) {
	t.Parallel()

	provider := newMapProvider(t, fstest.MapFS{
		".rules":     &fstest.MapFile{Data: []byte("ok\n")},
		"a/.rules":   &fstest.MapFile{Data: []byte("invalid[\n")},
		"a/b/.rules": &fstest.MapFile{Data: []byte("*.tmp\n")},
	}, ProviderOptions{
		RulesFileName:  ".rules",
		OverrideRules:  []Rule{{Action: ActionInclude, Pattern: "a/b/file.tmp"}},
		MatcherOptions: MatcherOptions{DefaultAction: ActionExclude},
	})

	if _, err := provider.Decide("a/b/file.tmp", false); !errors.Is(err, ErrInvalidPattern) {
		t.Fatalf("Decide error=%v, want malformed ancestor source", err)
	}

	if _, err := provider.Decide("a", true); err != nil {
		t.Fatalf("Decide directory itself: %v; child rules must not be loaded", err)
	}

	if _, err := provider.Decide("a/file", false); !errors.Is(err, ErrInvalidPattern) {
		t.Fatalf("Decide child error=%v, want malformed containing rules", err)
	}
}

// TestProviderUsesVirtualNamesWithoutNativePathRules verifies slash-only semantics.
func TestProviderUsesVirtualNamesWithoutNativePathRules(t *testing.T) {
	t.Parallel()

	provider := newMapProvider(t,
		fstest.MapFS{
			"dir\\name/.rules": &fstest.MapFile{Data: []byte("*.tmp\n")},
			"space dir/.rules": &fstest.MapFile{Data: []byte("*.tmp\n")},
			"C:foo/.rules":     &fstest.MapFile{Data: []byte("*.tmp\n")},
			"C:/foo/.rules":    &fstest.MapFile{Data: []byte("*.tmp\n")},
		}, ProviderOptions{
			RulesFileName: ".rules",
			MatcherOptions: MatcherOptions{
				DefaultAction: ActionInclude,
			},
		},
	)

	for _, candidate := range []string{
		`dir\name/file.tmp`,
		"space dir/file.tmp",
		"C:foo/file.tmp",
		"C:/foo/file.tmp",
	} {
		result, err := provider.Decide(candidate, false)
		if err != nil || result.Source != SourceFile {
			t.Errorf("Decide(%q)=(%+v, %v), want virtual file rules", candidate, result, err)
		}
	}

	if _, err := provider.Decide(`C:foo`, false); err != nil {
		t.Fatalf("valid colon path: %v", err)
	}

	result, err := provider.Decide(`dir\name/file.tmp`, false)
	if err != nil || result.Source != SourceFile || result.RulesFile != `dir\name/.rules` {
		t.Fatalf("virtual backslash source=(%+v, %v)", result, err)
	}

	if _, err := provider.Decide(`a\b`, false); err != nil {
		t.Fatalf("literal backslash candidate: %v", err)
	}

	nameProvider := newMapProvider(t,
		fstest.MapFS{
			"C:rules": &fstest.MapFile{Data: []byte("*.tmp\n")},
		},
		ProviderOptions{
			RulesFileName:  "C:rules",
			MatcherOptions: MatcherOptions{DefaultAction: ActionInclude},
		},
	)

	nameResult, err := nameProvider.Decide("file.tmp", false)
	if err != nil || nameResult.Source != SourceFile || nameResult.RulesFile != "C:rules" {
		t.Fatalf("virtual filename result=(%+v, %v)", nameResult, err)
	}
}

// TestProviderOSDirFSReadsNativeRules verifies integration with a native directory backend.
func TestProviderOSDirFSReadsNativeRules(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	rulesPath := filepath.Join(root, ".rules")

	if err := os.WriteFile(rulesPath, []byte("*.tmp\n"), 0o600); err != nil {
		t.Fatalf("WriteFile(%s): %v", rulesPath, err)
	}

	provider, err := NewProvider(
		os.DirFS(root),
		ProviderOptions{
			RulesFileName:  ".rules",
			MatcherOptions: MatcherOptions{DefaultAction: ActionInclude},
		},
	)
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	result, err := provider.Decide("file.tmp", false)
	if err != nil ||
		result.Action != ActionExclude ||
		result.Source != SourceFile {
		t.Fatalf(
			"Decide(file.tmp)=(%+v, %v), want native rules file match",
			result, err,
		)
	}
}

// TestProviderCaseInsensitiveDoesNotFoldFilesystemLookups verifies policy folding stays separate.
func TestProviderCaseInsensitiveDoesNotFoldFilesystemLookups(t *testing.T) {
	t.Parallel()

	backend := &countingFS{fsys: fstest.MapFS{
		"Textures/.rules": &fstest.MapFile{Data: []byte("*.TMP\n")},
	}}
	provider := newCountingProvider(t, backend,
		ProviderOptions{
			RulesFileName:  ".rules",
			BaseRules:      []Rule{{Action: ActionExclude, Pattern: "*.BASE"}},
			OverrideRules:  []Rule{{Action: ActionExclude, Pattern: "*.OVERRIDE"}},
			MatcherOptions: MatcherOptions{DefaultAction: ActionInclude, CaseInsensitive: true},
		},
	)

	lowerResult, err := provider.Decide("textures/file.tmp", false)
	if err != nil || lowerResult.Source != SourceNone {
		t.Fatalf(
			"lowercase directory result=(%+v, %v), want no file match",
			lowerResult, err,
		)
	}

	upperResult, err := provider.Decide("Textures/file.tmp", false)
	if err != nil ||
		upperResult.Source != SourceFile ||
		upperResult.Action != ActionExclude {
		t.Fatalf(
			"original-case directory result=(%+v, %v), want file match",
			upperResult, err,
		)
	}

	if backend.openCount("textures/.rules") != 1 || backend.openCount("Textures/.rules") != 1 {
		t.Fatalf(
			"filesystem lookup paths were folded: %+v",
			backend.openCounts(),
		)
	}

	for _, test := range []struct {
		path   string
		source RuleSource
	}{
		{path: "asset.BASE", source: SourceBase},
		{path: "asset.OVERRIDE", source: SourceOverride},
	} {
		result, err := provider.Decide(test.path, false)
		if err != nil ||
			result.Source != test.source ||
			result.Action != ActionExclude {
			t.Errorf(
				"Decide(%q)=(%+v, %v), want case-folded %s match",
				test.path, result, err, test.source,
			)
		}
	}
}

// TestProviderOpenErrorsAndClose verifies only ErrNotExist means absence.
func TestProviderOpenErrorsAndClose(t *testing.T) {
	t.Parallel()

	openFailure := errors.New("backend unavailable")
	backend := &countingFS{
		fsys:       fstest.MapFS{},
		openErrors: map[string]error{".rules": openFailure},
	}
	provider := newCountingProvider(t, backend, ProviderOptions{RulesFileName: ".rules"})

	for range 2 {
		if _, err := provider.Decide("one", false); !errors.Is(err, openFailure) {
			t.Fatalf("Decide error=%v, want wrapped open error", err)
		}
	}

	if got := backend.openCount(".rules"); got != 1 {
		t.Fatalf("open count for cached failure=%d, want 1", got)
	}

	readFailure := errors.New("read failed")
	readBackend := &countingFS{
		fsys:       fstest.MapFS{".rules": &fstest.MapFile{Data: []byte("*.tmp\n")}},
		readErrors: map[string]error{".rules": readFailure},
	}
	readProvider := newCountingProvider(
		t, readBackend, ProviderOptions{RulesFileName: ".rules"},
	)

	if _, err := readProvider.Decide("one", false); !errors.Is(err, readFailure) {
		t.Fatalf("read error=%v, want wrapped failure", err)
	}

	if got := readBackend.closed.Load(); got != 1 {
		t.Fatalf("closed files=%d, want 1", got)
	}
}

// TestProviderCachesMissesAndSnapshots verifies cache lifetime and recreation behavior.
func TestProviderCachesMissesAndSnapshots(t *testing.T) {
	t.Parallel()

	files := fstest.MapFS{}
	backend := &countingFS{fsys: files}
	provider := newCountingProvider(t, backend, ProviderOptions{})

	for _, name := range []string{"one", "two"} {
		if _, err := provider.Decide(name, false); err != nil {
			t.Fatalf("Decide(%q): %v", name, err)
		}
	}

	if got := backend.openCount(".pathrules"); got != 1 {
		t.Fatalf("missing rules file opened %d times, want cached miss", got)
	}

	files[".pathrules"] = &fstest.MapFile{Data: []byte("*.tmp\n")}
	oldResult, err := provider.Decide("old.tmp", false)

	if err != nil || oldResult.Source != SourceNone {
		t.Fatalf("old provider result=(%+v, %v), want cached miss", oldResult, err)
	}

	newProvider := newMapProvider(t, files, ProviderOptions{})
	newResult, err := newProvider.Decide("new.tmp", false)

	if err != nil || newResult.Source != SourceFile {
		t.Fatalf("new provider result=(%+v, %v), want changed source", newResult, err)
	}
}

// TestProviderEmptyAndInvalidInputsDoNotAccessFS verifies validation precedes loading.
func TestProviderEmptyAndInvalidInputsDoNotAccessFS(t *testing.T) {
	t.Parallel()

	backend := &countingFS{fsys: fstest.MapFS{}}
	provider := newCountingProvider(t, backend, ProviderOptions{})

	results, err := provider.DecideInDir(".", nil)
	if err != nil || results == nil || len(results) != 0 {
		t.Fatalf("empty batch=(%v, %v), want non-nil empty result", results, err)
	}

	if _, err := provider.DecideInDir(
		".",
		[]DirEntry{{Name: "ok"}, {Name: "../bad"}},
	); !errors.Is(
		err,
		ErrInvalidEntryName,
	) {
		t.Fatalf("invalid batch entry error=%v", err)
	}

	if _, err := provider.Decide("a/../b", false); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("invalid candidate error=%v", err)
	}

	if _, err := provider.ForDir(""); !errors.Is(err, ErrInvalidPath) {
		t.Fatalf("empty directory context error=%v", err)
	}

	if got := len(backend.openCounts()); got != 0 {
		t.Fatalf("invalid/empty calls opened %d files", got)
	}
}

// TestProviderPreparedMatcherSurvivesBackendClosure verifies no later FS dependency.
func TestProviderPreparedMatcherSurvivesBackendClosure(t *testing.T) {
	t.Parallel()

	backend := &countingFS{fsys: fstest.MapFS{".rules": &fstest.MapFile{Data: []byte("*.tmp\n")}}}
	provider := newCountingProvider(t, backend, ProviderOptions{RulesFileName: ".rules"})

	for _, candidate := range []string{"first.tmp", "second.tmp"} {
		if _, err := provider.Decide(candidate, false); err != nil {
			t.Fatalf("Decide(%q): %v", candidate, err)
		}
	}

	if got := backend.openCount(".rules"); got != 1 {
		t.Fatalf("cached rules file opened %d times, want 1", got)
	}

	prepared, err := provider.ForDir(".")
	if err != nil {
		t.Fatalf("ForDir: %v", err)
	}

	if got := backend.closed.Load(); got != 1 {
		t.Fatalf("closed files after preparation=%d, want 1", got)
	}

	backend.rejectOpens.Store(true)

	result, err := prepared.Decide("file.tmp", false)
	if err != nil || result.Source != SourceFile {
		t.Fatalf("prepared decision=(%+v, %v)", result, err)
	}

	const readers = 8

	errorsFound := make(chan error, readers)

	var group sync.WaitGroup

	group.Add(readers)

	for range readers {
		go func() {
			defer group.Done()

			decision, err := prepared.Decide("parallel.tmp", false)
			if err == nil && decision.Source != SourceFile {
				err = fmt.Errorf("unexpected prepared result: %+v", decision)
			}

			errorsFound <- err
		}()
	}

	group.Wait()
	close(errorsFound)

	for err := range errorsFound {
		if err != nil {
			t.Error(err)
		}
	}

	if got := backend.openCount(".rules"); got != 1 {
		t.Fatalf("prepared decision caused another open: %d opens", got)
	}
}

// TestProviderSingleConcurrentLoadPerKey verifies one open serves same-key callers.
func TestProviderSingleConcurrentLoadPerKey(t *testing.T) {
	t.Parallel()

	backend := &countingFS{
		fsys:    fstest.MapFS{".rules": &fstest.MapFile{Data: []byte("*.tmp\n")}},
		blockOn: ".rules",
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	provider := newCountingProvider(t, backend, ProviderOptions{RulesFileName: ".rules"})

	const callers = 12

	ready := make(chan struct{}, callers)
	errorsFound := make(chan error, callers)

	var group sync.WaitGroup

	group.Add(callers)

	for range callers {
		go func() {
			defer group.Done()

			ready <- struct{}{}

			result, err := provider.Decide("file.tmp", false)
			if err == nil && result.Source != SourceFile {
				err = fmt.Errorf("unexpected result: %+v", result)
			}

			errorsFound <- err
		}()
	}

	for range callers {
		<-ready
	}

	<-backend.started
	close(backend.release)
	group.Wait()
	close(errorsFound)

	for err := range errorsFound {
		if err != nil {
			t.Error(err)
		}
	}

	if got := backend.openCount(".rules"); got != 1 {
		t.Fatalf("concurrent open count=%d, want 1", got)
	}

	unrelated := &countingFS{
		fsys:    fstest.MapFS{},
		blockOn: "a/.pathrules",
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	unrelatedProvider := newCountingProvider(t, unrelated, ProviderOptions{})
	firstDone := make(chan error, 1)

	go func() {
		_, err := unrelatedProvider.Decide("a/file", false)
		firstDone <- err
	}()

	<-unrelated.started

	secondDone := make(chan error, 1)

	go func() {
		_, err := unrelatedProvider.Decide("b/file", false)
		secondDone <- err
	}()

	select {
	case err := <-secondDone:
		if err != nil {
			t.Fatalf("unrelated key decision: %v", err)
		}

	case <-time.After(time.Second):
		t.Fatal("unrelated cache key waited for blocked filesystem I/O")
	}

	close(unrelated.release)

	if err := <-firstDone; err != nil {
		t.Fatalf("blocked key decision: %v", err)
	}
}

// TestNewProviderValidatesOptionsWithoutRules verifies eager option validation.
func TestNewProviderValidatesOptionsWithoutRules(t *testing.T) {
	t.Parallel()

	if _, err := NewProvider(
		nil, ProviderOptions{},
	); !errors.Is(err, ErrInvalidProviderOptions) {
		t.Fatalf("nil fs error=%v", err)
	}

	for _, options := range []ProviderOptions{
		{ParseOptions: ParseOptions{CommentPrefix: "#", NegationPrefix: "#!"}},
		{MatcherOptions: MatcherOptions{DefaultAction: Action(99)}},
		{RulesFileName: "../bad"},
		{RulesFileName: "."},
		{OverrideRules: []Rule{{Action: ActionUnknown, Pattern: "*.tmp"}}},
	} {
		if _, err := NewProvider(fstest.MapFS{}, options); err == nil {
			t.Errorf("NewProvider(%+v) succeeded, want validation error", options)
		}
	}
}

// newMapProvider constructs a Provider over an in-memory filesystem.
func newMapProvider(t *testing.T, files fstest.MapFS, options ProviderOptions) *Provider {
	t.Helper()

	provider, err := NewProvider(files, options)
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	return provider
}

// newCountingProvider constructs a Provider over an instrumented filesystem.
func newCountingProvider(t *testing.T, backend *countingFS, options ProviderOptions) *Provider {
	t.Helper()

	provider, err := NewProvider(backend, options)
	if err != nil {
		t.Fatalf("NewProvider: %v", err)
	}

	return provider
}

// Open records and delegates one virtual path open.
func (c *countingFS) Open(name string) (fs.File, error) {
	c.mu.Lock()

	if c.opens == nil {
		c.opens = make(map[string]int)
	}

	c.opens[name]++
	err := c.openErrors[name]
	c.mu.Unlock()

	if c.rejectOpens.Load() {
		return nil, fs.ErrPermission
	}

	if err != nil {
		return nil, err
	}

	if name == c.blockOn && c.started != nil {
		close(c.started)
		<-c.release
	}

	file, err := c.fsys.Open(name)
	if err != nil {
		return nil, err
	}

	if readErr := c.readErrors[name]; readErr != nil {
		// Read returns this injected failure after a successful Open.
		//nolint:nilerr // The file wrapper returns the failure from Read.
		return &failingReadFile{File: file, err: readErr, closed: &c.closed}, nil
	}

	return &trackingFile{File: file, closed: &c.closed}, nil
}

// openCount returns how many times a virtual path was opened.
func (c *countingFS) openCount(name string) int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return c.opens[name]
}

// openCounts returns a copy of paths opened by the backend.
func (c *countingFS) openCounts() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()

	return maps.Clone(c.opens)
}

// Close closes the underlying file and records the call.
func (f *trackingFile) Close() error {
	f.closed.Add(1)

	return f.File.Close()
}

// Read returns the injected backend error.
func (f *failingReadFile) Read([]byte) (int, error) {
	return 0, f.err
}

// Close closes the underlying file and records the call.
func (f *failingReadFile) Close() error {
	f.closed.Add(1)

	return f.File.Close()
}
