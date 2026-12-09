<!-- markdownlint-disable MD024 -->
# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog][],
and this project adheres to [Semantic Versioning][].

<!--
## Unreleased

### Added
### Changed
### Removed
-->

## [0.4.0][] - 2026-12-09

### Added

* `ParseRulesLines` for structured rule sources.
* `QuotePattern` for escaping literal paths.
* `ExtensionRules` for configurable extension-based rules.
* POSIX character classes and Unicode code-point wildcards.
* UTF-8 BOM support in rule files.
* `ProviderOptions.OverrideRules` for highest-priority rules.
* `Provider.ForDir` and `DirMatcher` for reusable directory-local decisions.
* Winning-rule source and file metadata in `MatchResult`.

### Changed

* **Breaking**: paths must be canonical, relative, valid UTF-8 virtual paths.
  Matcher decision methods now return validation errors.
* **Breaking**: patterns containing internal `/` are relative to rule source.
  Use `**/` for recursive matching.
* **Breaking**: backslash escaping is always enabled.
* **Breaking**: `MatchResult` uses action and source metadata
  instead of boolean fields,
  with `Included()`, `Excluded()` and `Matched()` methods.
* **Breaking**: `NewProvider` accepts `fs.FS` instead of a native root path.
  Root directory context is represented by `.`.
* **Breaking**: `Action` uses lowercase text tokens
  instead of numeric JSON values.
* Malformed patterns and invalid options are rejected.
* Preserve significant whitespace and escaped literals.
* Rule parsing and brace expansion enforce resource limits.
* `ExtensionRules` preserves case and escapes literal suffixes.

### Fixed

* Directory-only matching and inheritance.
* Recursive wildcards and character-class matching across path boundaries.
* Unicode matching and ASCII case-insensitive character classes.
* Escaped prefixes and trailing-space handling.
* Anchoring and directory-only semantics in brace alternatives.
* Consistent single-entry and batch Provider decisions.

### Removed

* `MatcherOptions.EnableEscaping`.
* `ProviderOptions.EnableSymlinkEscapeCheck`.
  Filesystem containment is now the caller's responsibility.
* `ParseExtensions` and `MergeRules`.
* `Provider.IncludedInDir` and `Provider.ExcludedInDir`.
* `ErrNilProvider`, `ErrPathOutsideRoot` and `ErrRulesPathOutsideRoot`.

[0.4.0]: https://github.com/WoozyMasta/pathrules/compare/v0.3.0...v0.4.0

## [0.3.0][] - 2026-08-07

### Added

* Optional brace alternation in patterns, e.g. `*.{md,txt}`,
  via `MatcherOptions.EnableBraceExpansion` (disabled by default).
  The grammar is strict: every `{` must open a complete,
  non-nested, >=2-alternative group, or it's a compile error.
* Optional backslash escaping of pattern metacharacters,
  e.g. `\*`, via `MatcherOptions.EnableEscaping` (disabled by default).

[0.3.0]: https://github.com/WoozyMasta/pathrules/compare/v0.2.0...v0.3.0

## [0.2.0][] - 2026-08-06

### Changed

* `ParseRules`, `ParseRulesString`, `LoadRulesFile`, and `LoadRulesFiles`
  now take a `ParseOptions` parameter controlling comment/negation prefixes,
  plain/negated rule actions, negation disabling, and trailing-space trimming.
  `LoadRulesFiles` signature is now
  `LoadRulesFiles(opts ParseOptions, paths ...string)`.
  `ProviderOptions` gains a `ParseOptions` field
  applied to every directory rules file.

[0.2.0]: https://github.com/WoozyMasta/pathrules/compare/v0.1.3...v0.2.0

## [0.1.3][] - 2026-07-01

### Changed

* `Matcher.Decide` scans compiled rules from the end
  and stops at the first match instead of always scanning all rules,
  since last-match-wins semantics guarantee the first hit found
  in reverse is already the answer: ~24% faster
  in the `MatcherDecide` benchmark, up to ~23% faster.
* Reduced allocations when compiling rules: `NewMatcher` and `NewProvider`
  (for non-empty `BaseRules`) allocate ~6-11% less,
  and `NewProvider` no longer allocates when `BaseRules` is empty.
* `Provider` skips redundant path re-normalization internally:
  up to ~69% faster on deep directory chains, ~15-28% faster elsewhere.

### Added

* Fuzz tests and expanded benchmark and test coverage.

[0.1.3]: https://github.com/WoozyMasta/pathrules/compare/v0.1.2...v0.1.3

## [0.1.2][] - 2026-02-21

### Added

* `ParseExtensions` helper for converting extension lists to include rules.

[0.1.2]: https://github.com/WoozyMasta/pathrules/compare/v0.1.1...v0.1.2

## [0.1.1][] - 2026-02-18

### Fixed

* Anchored component patterns now match root-relative paths correctly:
  `/root.txt` matches `root.txt` and `/root.txt` does not match `dir/root.txt`

[0.1.1]: https://github.com/WoozyMasta/pathrules/compare/v0.1.0...v0.1.1

## [0.1.0][] - 2026-02-18

### Added

* First public release

[0.1.0]: https://github.com/WoozyMasta/pathrules/v0.1.0

<!--links-->
[Keep a Changelog]: https://keepachangelog.com/en/1.1.0/
[Semantic Versioning]: https://semver.org/spec/v2.0.0.html
