// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

/*
Package pathrules implements gitignore-like path matching with reusable include/exclude policies.

The package is intentionally generic and can be used for ignore workflows, allow-list workflows,
compression selection, conversion selection, and other path-based pipelines.

Basic flow:
  - parse rules from streams, strings, structured lines or files
    (`ParseRules`, `ParseRulesString`, `ParseRulesLines`, `LoadRulesFile`, `LoadRulesFiles`)
  - customize parsing (`ParseOptions`):
    plain/negated actions, comment and negation prefixes, negation disabling, trailing-space handling
  - optionally enable brace alternation patterns like "*.{md,txt}"
    (`MatcherOptions.EnableBraceExpansion`, disabled by default)
  - backslash escapes the next code point in patterns, including metacharacters
    (always enabled and independent of brace expansion)
  - quote literal patterns (`QuotePattern`) or build extension rules (`ExtensionRules`)
  - compile matcher (`NewMatcher`)
  - ask for a decision (`Decide` / `Included` / `Excluded`),
    which validates and may reject non-canonical candidate paths;
    `MatchResult` reports action and winning-rule provenance

For hierarchical rule files, use `Provider`:
  - create provider with root directory and rules file name
  - evaluate paths relative to that root
  - provider caches compiled directory matchers
  - for one-directory batches use `DecideInDir` / `IncludedInDir`
  - optional symlink/junction escape hardening: `EnableSymlinkEscapeCheck` (disabled by default)
*/
package pathrules
