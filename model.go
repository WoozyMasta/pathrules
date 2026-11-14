// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import "fmt"

const (
	// ActionUnknown is unset/invalid action placeholder.
	ActionUnknown Action = iota
	// ActionExclude means matching path should be excluded.
	ActionExclude
	// ActionInclude means matching path should be included.
	ActionInclude
)

const (
	// SourceNone indicates the matcher used its default action.
	SourceNone RuleSource = iota
	// SourceMatcher identifies a standalone Matcher rule.
	SourceMatcher
	// SourceBase identifies Provider base rules.
	SourceBase
	// SourceFile identifies rules loaded from a directory file.
	SourceFile
	// SourceOverride identifies Provider override rules.
	SourceOverride
)

// Rule is one user-visible path rule.
type Rule struct {
	// Pattern is a gitignore-like pattern.
	Pattern string `json:"pattern" yaml:"pattern"`
	// Action is a decision action applied when the rule matches.
	Action Action `json:"action" yaml:"action"`
}

// MatcherOptions controls matcher behavior.
type MatcherOptions struct {
	// CaseInsensitive enables ASCII case-insensitive matching.
	CaseInsensitive bool `json:"case_insensitive,omitempty" yaml:"case_insensitive,omitempty"`

	// DefaultAction is applied when no rule matched.
	DefaultAction Action `json:"default_action,omitempty" yaml:"default_action,omitempty"`

	// EnableBraceExpansion enables "{a,b,c}" alternatives,
	// an optional pathrules extension that is not part of Gitignore syntax.
	//
	// Alternatives are expanded into a cartesian product at compile time.
	// Disabled by default, so "{" and "}" stay literal for existing rule sets.
	//
	// When enabled, "{" always starts an alternation group and must form a complete,
	// non-nested group with at least two comma-separated alternatives (not all empty);
	// anything else is ErrInvalidPattern. A literal "{" can be escaped with a backslash.
	EnableBraceExpansion bool `json:"enable_brace_expansion,omitempty" yaml:"enable_brace_expansion,omitempty"`
}

// MatchResult is a deterministic decision and its winning rule provenance.
type MatchResult struct {
	// RulesFile is the root-relative rules file that supplied a winning rule.
	RulesFile string `json:"rules_file,omitempty" yaml:"rules_file,omitempty"`

	// RuleIndex is the winning rule's zero-based index, or -1 when no rule matched.
	RuleIndex int `json:"rule_index" yaml:"rule_index"`

	// Action is the winning rule action or effective default action.
	Action Action `json:"action" yaml:"action"`

	// Source identifies the winning rule layer, or SourceNone when the default applied.
	Source RuleSource `json:"source" yaml:"source"`
}

// Action represents a decision action of one rule.
type Action uint8

// RuleSource identifies the rule layer that produced a match.
type RuleSource uint8

// String returns Action's canonical lowercase token or a diagnostic for invalid values.
func (a Action) String() string {
	switch a {
	case ActionUnknown:
		return "unknown"

	case ActionExclude:
		return "exclude"

	case ActionInclude:
		return "include"

	default:
		return fmt.Sprintf("Action(%d)", a)
	}
}

// MarshalText implements encoding.TextMarshaler using Action's canonical token.
func (a Action) MarshalText() ([]byte, error) {
	if a > ActionInclude {
		return nil, fmt.Errorf("%w: invalid action %d", ErrInvalidRule, a)
	}

	return []byte(a.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler and changes a only on success.
func (a *Action) UnmarshalText(text []byte) error {
	var parsed Action

	switch string(text) {
	case "unknown":
		parsed = ActionUnknown

	case "exclude":
		parsed = ActionExclude

	case "include":
		parsed = ActionInclude

	default:
		return fmt.Errorf("%w: invalid action token %q", ErrInvalidRule, text)
	}

	*a = parsed

	return nil
}

// String returns RuleSource's canonical lowercase token or a diagnostic for invalid values.
func (s RuleSource) String() string {
	switch s {
	case SourceNone:
		return "none"

	case SourceMatcher:
		return "matcher"

	case SourceBase:
		return "base"

	case SourceFile:
		return "file"

	case SourceOverride:
		return "override"

	default:
		return fmt.Sprintf("RuleSource(%d)", s)
	}
}

// MarshalText implements encoding.TextMarshaler using RuleSource's canonical token.
func (s RuleSource) MarshalText() ([]byte, error) {
	if s > SourceOverride {
		return nil, fmt.Errorf("%w: invalid rule source %d", ErrInvalidRule, s)
	}

	return []byte(s.String()), nil
}

// UnmarshalText implements encoding.TextUnmarshaler and changes s only on success.
func (s *RuleSource) UnmarshalText(text []byte) error {
	var parsed RuleSource

	switch string(text) {
	case "none":
		parsed = SourceNone

	case "matcher":
		parsed = SourceMatcher

	case "base":
		parsed = SourceBase

	case "file":
		parsed = SourceFile

	case "override":
		parsed = SourceOverride

	default:
		return fmt.Errorf("%w: invalid rule source token %q", ErrInvalidRule, text)
	}

	*s = parsed

	return nil
}

// Matched reports whether a rule, rather than the default action, produced this result.
func (r MatchResult) Matched() bool {
	return r.Source != SourceNone
}

// Included reports whether this result's action is ActionInclude.
func (r MatchResult) Included() bool {
	return r.Action == ActionInclude
}

// Excluded reports whether this result's action is ActionExclude.
func (r MatchResult) Excluded() bool {
	return r.Action == ActionExclude
}

// applyDefaults fills zero-valued options with defaults.
func (opts *MatcherOptions) applyDefaults() {
	if opts.DefaultAction == ActionUnknown {
		opts.DefaultAction = ActionInclude
	}
}

// valid reports whether action value is supported.
func (a Action) valid() bool {
	return a == ActionExclude || a == ActionInclude
}
