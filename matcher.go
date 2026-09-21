// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import "slices"

// Matcher evaluates path decisions against compiled ordered rules.
type Matcher struct {
	compiled        []compiledRule
	defaultAction   Action
	caseInsensitive bool
}

// NewMatcher compiles ordered rules into matcher.
func NewMatcher(rules []Rule, opts MatcherOptions) (*Matcher, error) {
	opts.applyDefaults()

	compiled := make([]compiledRule, 0, len(rules))
	for _, rule := range rules {
		cr, err := compileRule(rule, opts)
		if err != nil {
			return nil, err
		}

		compiled = append(compiled, cr)
	}

	return &Matcher{
		compiled:        compiled,
		defaultAction:   opts.DefaultAction,
		caseInsensitive: opts.CaseInsensitive,
	}, nil
}

// Decide returns deterministic include/exclude decision for one path.
//
// Decision policy:
//   - last matched rule wins
//   - if no rule matched, default action is used
func (m *Matcher) Decide(path string, isDir bool) MatchResult {
	return m.decideNormalized(normalizePath(path), isDir)
}

// Included reports whether path is included by decision policy.
func (m *Matcher) Included(path string, isDir bool) bool {
	return m.Decide(path, isDir).Included
}

// Excluded reports whether path is excluded by decision policy.
func (m *Matcher) Excluded(path string, isDir bool) bool {
	return !m.Decide(path, isDir).Included
}

// decideNormalized evaluates a candidate that the caller guarantees is already in normalizePath's
// normal form (e.g. Provider trims a known-clean prefix off an already-normalized path per ancestor directory).
// Skipping re-normalization here matters:
// profiling showed normalizePath accounting for roughly a third of CPU time in Provider.DecideInDir,
// since every per-directory matcher call was re-normalizing an already-clean candidate.
func (m *Matcher) decideNormalized(candidate string, isDir bool) MatchResult {
	if m.caseInsensitive {
		candidate = asciiLower(candidate)
	}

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
		res.Included = v.source.Action == ActionInclude

		break
	}

	return res
}
