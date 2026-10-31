# pathrules

Reusable gitignore-like path rule engine for include/exclude workflows.

## Installation

```shell
go get github.com/woozymasta/pathrules
```

## Features

* gitignore-like patterns: `*`, `?`, `**`, `**/`, `[char-class]`
* optional brace alternation: `{a,b,c}` (`EnableBraceExpansion`, off by default)
* backslash escaping of the next code point: `\*`, `\{`, `\\`, ...
* optional ASCII-only case-insensitive matching, disabled by default on every OS
* leading `/` anchored rules
* trailing `/` directory-only rules
* `!` negation support
* deterministic `last match wins`
* two policy modes:
  * ignore mode (`DefaultAction: ActionInclude`)
  * allow-list mode (`DefaultAction: ActionExclude`)

## Quick Start

```go
rules, err := pathrules.ParseRulesString(`
*.tmp
!keep.tmp
`, pathrules.ParseOptions{})
if err != nil {
	return err
}

m, err := pathrules.NewMatcher(rules, pathrules.MatcherOptions{
	DefaultAction: pathrules.ActionInclude,
})
if err != nil {
	return err
}

_, err = m.Included("keep.tmp", false)
if err != nil {
	return err
}
```

## Custom Parse Options

`ParseOptions` controls how plain and negated (`!`-prefixed) lines
are mapped to actions, and lets comment/negation prefixes be reconfigured.
The default mapping
(plain lines exclude, `!` includes) is the gitignore convention;
inverting it gives an allow-list where plain lines include and `!` excludes:

```go
rules, err := pathrules.ParseRulesLines([]string{"*.c", "!*.tmp"}, pathrules.ParseOptions{
	PlainAction:   pathrules.ActionInclude,
	NegatedAction: pathrules.ActionExclude,
})
if err != nil {
	return err
}
matcher, err := pathrules.NewMatcher(rules, pathrules.MatcherOptions{
	DefaultAction: pathrules.ActionExclude,
})
if err != nil {
	return err
}
_, err = matcher.Included("main.c", false)
if err != nil {
	return err
}
```

Each element is one physical line; parse errors report its one-based position.
Comments and blank lines are omitted, so `MatchResult.RuleIndex` indexes the
compact parsed rules. Keep `rules` to display the winning pattern.

Other `ParseOptions` fields: `DisableNegation`
(treat `!` as a literal character instead of a prefix),
`CommentPrefix`/`NegationPrefix` (custom tokens instead of `#`/`!`),
`KeepTrailingSpaces` (skip trailing-space trimming).

## Brace Alternation

`{a,b,c}` alternation is opt-in via `MatcherOptions.EnableBraceExpansion`;
disabled by default so `{` and `}` stay literal for existing rule sets.
Each rule pattern is expanded into its alternatives at compile time
(a rule like `/CHANGELOG.{md,txt}` still counts and matches as one rule):

```go
m, _ := pathrules.NewMatcher([]pathrules.Rule{
    {Action: pathrules.ActionInclude, Pattern: "/README{,.md,.txt}"},
}, pathrules.MatcherOptions{
    DefaultAction:        pathrules.ActionExclude,
    EnableBraceExpansion: true,
})

_, _ = m.Included("README", false)    // true
_, _ = m.Included("README.md", false) // true
```

Empty alternatives (`{,.md}`) and multiple groups (cartesian product,
`{foo,bar}-{one,two}`) are supported; groups may contain `/`.
Expansion is capped at 256 alternatives per pattern.

The grammar is strict: once enabled, every `{` must open a complete,
non-nested group with at least two comma-separated alternatives
that are not all empty
(so `foo{bar}`, `foo{}`, and `foo{,}` are all compile errors, not literal text).
Escape a literal brace with a backslash.

## Escaping

`\X` matches the next code point literally.
Escaping is always enabled and independent of brace expansion.
Use `/` for path separators; `\/` is also accepted as a separator.
A dangling escape is an invalid pattern:

```go
m, _ := pathrules.NewMatcher([]pathrules.Rule{
    {Action: pathrules.ActionInclude, Pattern: `file\*.txt`},
}, pathrules.MatcherOptions{
    DefaultAction: pathrules.ActionExclude,
})

_, _ = m.Included("file*.txt", false) // true, literal "*"
_, _ = m.Included("fileA.txt", false) // false
```

Candidate paths must be valid UTF-8 canonical relative virtual paths.
They cannot be empty or absolute,
contain empty, `.` or `..` components, or contain NUL.
Invalid candidates return `ErrInvalidPath`
from `Decide`, `Included` and `Excluded`.

Unlike Git, malformed patterns return errors. Directory-only rules match
descendants during direct decisions; pathrules does not implement Git's
directory-pruning behavior.

`MatcherOptions.CaseInsensitive` folds only ASCII letters.
It is false by default on every platform;
non-ASCII case variants remain distinct.
Use `QuotePattern` to create a literal `Rule.Pattern`.

## Recursive Provider

```go
p, _ := pathrules.NewProvider(os.DirFS("/project"), pathrules.ProviderOptions{
    RulesFileName: ".pboignore",
    BaseRules: []pathrules.Rule{
        {Action: pathrules.ActionInclude, Pattern: "*.c"},
    },
    OverrideRules: []pathrules.Rule{
        {Action: pathrules.ActionExclude, Pattern: "vendor/**"},
    },
    MatcherOptions: pathrules.MatcherOptions{
        DefaultAction: pathrules.ActionExclude,
    },
})

ok, _ := p.Included("scripts/main.c", false)
_ = ok
```

`Provider` reads rules through `fs.FS`. Reuse it for one stable directory walk;
`ForDir` prepares repeated decisions in one directory,
and `DecideInDir` handles one-off batches.
Priority is override rules, deepest directory file to root, base rules, then
the default. The Provider caches files, misses and errors; create another to
observe filesystem changes. `MatchResult.Source`, `RulesFile` and `RuleIndex`
identify the winning layer, file and compact rule index.

`os.DirFS` follows symlinks.
For a rooted backend, callers on Go 1.24+
can use `os.OpenRoot(...).FS()` and close the root themselves;
`Provider` does not own the supplied filesystem.
Matching is a filter, not extraction or authorization validation.

## Extensions Helper

For workflows that configure only file extensions:

```go
exts := []string{"rvmat", ".paa", "*.ogg"}

rules, err := pathrules.ExtensionRules(exts, pathrules.ActionInclude)
if err != nil {
    panic(err)
}
// []Rule{
//   {Action: ActionInclude, Pattern: "*.rvmat"},
//   {Action: ActionInclude, Pattern: "*.paa"},
//   {Action: ActionInclude, Pattern: "*.ogg"},
// }
```
