// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import "fmt"

const (
	// maxCompiledPatterns caps the total alternatives, including rules without braces.
	maxCompiledPatterns = maxRules
	// maxCompiledPatternBytes caps the combined text of all compiled alternatives.
	maxCompiledPatternBytes = 1 << 20
)

// Matcher evaluates path decisions against compiled ordered rules.
type Matcher struct {
	compiled        []compiledRule    // compiled preserves source rule order and provenance indices.
	patterns        []compiledPattern // patterns stores alternatives referenced by compiled rules.
	defaultAction   Action            // defaultAction is used when no rule matches.
	caseInsensitive bool              // caseInsensitive enables ASCII folding for candidates.
}

// NewMatcher compiles ordered rules into matcher.
// It returns [ErrLimitExceeded] if the rules produce more than 16,384 patterns
// or more than 1 MiB of pattern text after escape normalization and brace expansion.
func NewMatcher(rules []Rule, opts MatcherOptions) (*Matcher, error) {
	opts.applyDefaults()

	if !opts.DefaultAction.valid() {
		return nil, fmt.Errorf("%w: unsupported default action %d", ErrInvalidMatcherOptions, opts.DefaultAction)
	}

	if len(rules) > maxRules {
		return nil, fmt.Errorf("%w: matcher has %d rules, maximum is %d", ErrLimitExceeded, len(rules), maxRules)
	}

	compiled := make([]compiledRule, 0, len(rules))
	patterns := make([]compiledPattern, 0, len(rules))
	remainingBytes := maxCompiledPatternBytes

	for i, rule := range rules {
		cr, compiledPatterns, err := compileRule(rule, opts, patterns, &remainingBytes)
		if err != nil {
			return nil, fmt.Errorf("rule %d: %w", i, err)
		}

		compiled = append(compiled, cr)
		patterns = compiledPatterns
	}

	return &Matcher{
		compiled:        compiled,
		patterns:        patterns,
		defaultAction:   opts.DefaultAction,
		caseInsensitive: opts.CaseInsensitive,
	}, nil
}

// Decide returns a deterministic include/exclude decision for one valid path.
// It returns ErrInvalidPath when path is not canonical.
//
// Decision policy:
//   - last matched rule wins
//   - if no rule matched, default action is used
func (m *Matcher) Decide(path string, isDir bool) (MatchResult, error) {
	if err := validateCandidate(path); err != nil {
		return MatchResult{}, err
	}

	return m.decideValidated(path, isDir), nil
}

// Included reports whether path is included by decision policy.
func (m *Matcher) Included(path string, isDir bool) (bool, error) {
	decision, err := m.Decide(path, isDir)
	if err != nil {
		return false, err
	}

	return decision.Included(), nil
}

// Excluded reports whether path is excluded by decision policy.
func (m *Matcher) Excluded(path string, isDir bool) (bool, error) {
	decision, err := m.Decide(path, isDir)
	if err != nil {
		return false, err
	}

	return decision.Excluded(), nil
}

// decideValidated evaluates a candidate validated by the public boundary or Provider.
func (m *Matcher) decideValidated(candidate string, isDir bool) MatchResult {
	if m.caseInsensitive {
		candidate = asciiLower(candidate)
	}

	return m.decideFolded(candidate, isDir)
}

// decideFolded evaluates a validated candidate that has already been ASCII-folded when needed.
func (m *Matcher) decideFolded(candidate string, isDir bool) MatchResult {
	res := MatchResult{
		RuleIndex: -1,
		Action:    m.defaultAction,
		Source:    SourceNone,
	}

	// Scan backward: the first hit found this way is the highest-index match,
	// i.e. the last-match-wins winner, so it is safe to stop immediately.
	for i := len(m.compiled) - 1; i >= 0; i-- {
		v := &m.compiled[i]

		matched := false

		for j := v.patternStart; j < v.patternEnd; j++ {
			if m.patterns[j].matches(candidate, isDir) {
				matched = true

				break
			}
		}

		if !matched {
			continue
		}

		res.RuleIndex = i
		res.Action = v.action
		res.Source = SourceMatcher

		break
	}

	return res
}
