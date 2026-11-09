# pathrules

[pathrules] is a lightweight, dependency-free path filtering engine for Go,
inspired by `.gitignore`.

Define files and directories to include or exclude using familiar patterns.
Build ignore lists, allow-lists, resource classification policies,
and hierarchical filtering rules for CLI tools, build systems,
archive utilities, and asset pipelines.

## Installation

```shell
go get github.com/woozymasta/pathrules
```

## Features

* Gitignore-like glob patterns:
  `*`, `?`, `**`, `**/`, `[a-z]`, `[!abc]`, `[^abc]`, `[[:digit:]]`;
* Recursive matching: `**/*.md`, `assets/**`, `src/**/test.go`;
* Anchored patterns: `/README.md`, `/docs/*.md`;
* Directory-only patterns: `build/`, `/vendor/`;
* Negation and re-inclusion: `*.tmp`, `!keep.tmp`;
* Backslash escaping: `\*`, `\?`, `\[`, `\{`, `\\`;
* Optional brace expansion:
  `*.{md,txt,json}`, `/README{,.md,.txt}`, `{foo,bar}-{one,two}`;
* Optional ASCII case-insensitive matching;
* UTF-8 paths, Unicode wildcards, and strict pattern validation;
* Deterministic last-match-wins semantics;
* Hierarchical rule discovery with inherited policies and global overrides;
* Local, virtual, embedded, and archive filesystems through `fs.FS`;
* Precompiled patterns, specialized matching strategies,
  and cached directory rules;
* Immutable matchers safe for concurrent use.

## Filtering policies

Two filtering modes are supported
through configurable default and rule actions.

Ignore mode excludes matching paths and includes everything else by default:

```txt
*.tmp
build/
!build/release.zip
```

Allow-list mode inverts the rule actions to include matching paths
and exclude everything else by default:

```txt
*.go
/docs/**
!**/*_test.go
```

Unlike Gitignore, excluded directories
do not prevent individual descendants from being re-included.

## Configuration

Rule interpretation can be customized
through `ParseOptions` and `MatcherOptions`:

* `DefaultAction` - include or exclude unmatched paths.
* `PlainAction` and `NegatedAction` - control rule polarity.
* `CaseInsensitive` - ignore ASCII case differences.
* `EnableBraceExpansion` - enable `{a,b,c}` alternation,
  including empty alternatives and multiple groups,
  up to 256 expansions per rule.
* `CommentPrefix` and `NegationPrefix` - replace the default `#` and `!` tokens.
* `DisableNegation` - treat negation prefixes as literal text.
* `KeepTrailingSpaces` - preserve unescaped trailing spaces.

Default options follow Gitignore conventions wherever applicable.

## Rule sources

Rules can be parsed from text files, strings,
configuration arrays, or constructed programmatically.

Extension-based filtering accepts extension lists such as
`txt`, `png`, `*.ogg`, and `tar.gz`.

Literal paths containing pattern metacharacters
can be converted into escaped patterns using `QuotePattern`.

## Nested rule files

Similar to `.gitignore`, rule files can be placed in any directory.
Rules are inherited from parent directories,
with deeper rule files taking precedence.

The rule filename defaults to `.pathrules` and can be customized.
Global base and override rules allow applications to define policies
with the lowest and highest priority, respectively.

Rule files are loaded on demand, compiled once,
and cached for subsequent lookups.

<!-- links -->

[pathrules]: https://pkg.go.dev/github.com/woozymasta/pathrules
