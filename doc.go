// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

/*
Package pathrules implements gitignore-like path matching with reusable include/exclude policies.

The package is intentionally generic and can be used for ignore workflows, allow-list workflows,
compression selection, conversion selection, and other path-based pipelines.

Basic flow:

  - Parse rules from streams, strings, structured lines, or files with
    [ParseRules], [ParseRulesString], [ParseRulesLines], [LoadRulesFile], or [LoadRulesFiles].
  - Customize parsing with [ParseOptions].
  - Optionally enable brace alternation patterns like `*.{md,txt}`
    with [MatcherOptions.EnableBraceExpansion]; it is disabled by default.
  - Backslash escapes the next code point in patterns, including metacharacters.
  - Quote literal patterns with [QuotePattern] or build extension rules with [ExtensionRules].
  - Compile a matcher with [NewMatcher].
  - Get decisions with [Matcher.Decide], [Matcher.Included], or [Matchr.Excluded].
    These methods validate candidate paths and may reject non-canonical paths.
    [MatchResult] reports the action and winning-rule provenance.

For hierarchical policies, [Provider] loads and caches parent-directory rules,
then combines them with base and override rules.
*/
package pathrules
