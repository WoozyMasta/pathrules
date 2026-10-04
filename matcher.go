// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"fmt"
	"slices"
)

// Matcher evaluates path decisions against compiled ordered rules.
type Matcher struct {
	compiled        []compiledRule
	defaultAction   Action
	caseInsensitive bool
}

// NewMatcher compiles ordered rules into matcher.
func NewMatcher(rules []Rule, opts MatcherOptions) (*Matcher, error) {
	opts.applyDefaults()

	if !opts.DefaultAction.valid() {
		return nil, fmt.Errorf("%w: unsupported default action %d", ErrInvalidMatcherOptions, opts.DefaultAction)
	}

	if len(rules) > maxRules {
		return nil, fmt.Errorf("%w: matcher has %d rules, maximum is %d", ErrLimitExceeded, len(rules), maxRules)
	}

	compiled := make([]compiledRule, 0, len(rules))
	for i, rule := range rules {
		cr, err := compileRule(rule, opts)
		if err != nil {
			return nil, fmt.Errorf("rule %d: %w", i, err)
		}

		compiled = append(compiled, cr)
	}

	return &Matcher{
		compiled:        compiled,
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

	return decision.Included, nil
}

// Excluded reports whether path is excluded by decision policy.
func (m *Matcher) Excluded(path string, isDir bool) (bool, error) {
	decision, err := m.Decide(path, isDir)
	if err != nil {
		return false, err
	}

	return !decision.Included, nil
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
		Included:  m.defaultAction == ActionInclude,
		Matched:   false,
		RuleIndex: -1,
	}

	// Scan backward: the first hit found this way is the highest-index match,
	// i.e. the last-match-wins winner, so it is safe to stop immediately.
	for i := range slices.Backward(m.compiled) {
		v := &m.compiled[i]
		if !v.matches(candidate, isDir) {
			continue
		}

		res.Matched = true
		res.RuleIndex = i
		res.Included = v.action == ActionInclude

		break
	}

	return res
}
