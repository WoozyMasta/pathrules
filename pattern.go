// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const (
	// maxPatternBytes caps one direct or expanded pattern's encoded size.
	maxPatternBytes = 64 << 10
	// maxExpandedPatternBytes caps all brace alternatives from one source rule.
	maxExpandedPatternBytes = 1 << 20
	// maxRules caps a parsed or compiled rule set.
	maxRules = 16_384
)

// compiledRule indexes one source rule's brace-expanded alternatives.
// The rule and expansion limits keep its pattern indices within uint32.
type compiledRule struct {
	patternStart uint32 // patternStart is the first alternative in the matcher's pattern table.
	patternEnd   uint32 // patternEnd is the first pattern after this rule's alternatives.
	action       Action // action is the input rule's decision without retaining its pattern text.
}

// compiledPattern matches one validated pattern alternative.
type compiledPattern struct {
	re           *regexp.Regexp // re matches an object that is the complete pattern target.
	descendantRE *regexp.Regexp // descendantRE matches paths below a directory-only target.
}

// compileRule validates and appends one source rule's alternatives.
func compileRule(
	rule Rule,
	opts MatcherOptions,
	patterns []compiledPattern,
) (compiledRule, []compiledPattern, error) {
	if !rule.Action.valid() {
		return compiledRule{}, patterns, fmt.Errorf("%w: unsupported action %d", ErrInvalidRule, rule.Action)
	}

	if rule.Pattern == "" ||
		len(rule.Pattern) > maxPatternBytes ||
		strings.IndexByte(rule.Pattern, 0) >= 0 ||
		!utf8.ValidString(rule.Pattern) {
		if len(rule.Pattern) > maxPatternBytes {
			return compiledRule{}, patterns, fmt.Errorf(
				"%w: pattern exceeds %d bytes",
				ErrLimitExceeded,
				maxPatternBytes,
			)
		}

		return compiledRule{}, patterns, fmt.Errorf("%w: empty pattern or invalid text", ErrInvalidPattern)
	}

	pattern, err := normalizePatternEscapes(rule.Pattern)
	if err != nil {
		return compiledRule{}, patterns, fmt.Errorf("%w: %w", ErrInvalidPattern, err)
	}

	var alternatives []string

	if opts.EnableBraceExpansion && strings.IndexByte(pattern, '{') >= 0 {
		var groups []braceGroup

		groups, err = findBraceGroups(pattern)
		if err != nil {
			return compiledRule{}, patterns, err
		}

		if len(groups) > 0 {
			alternatives, err = expandBraceGroups(pattern, groups)
			if err != nil {
				return compiledRule{}, patterns, err
			}
		}
	}

	start := len(patterns)
	if len(alternatives) == 0 {
		item, err := compilePattern(pattern, opts.CaseInsensitive)
		if err != nil {
			return compiledRule{}, patterns, fmt.Errorf(
				"%w: pattern %q: %w",
				ErrInvalidPattern,
				rule.Pattern,
				err,
			)
		}

		patterns = append(patterns, item)
	} else {
		for _, alternative := range alternatives {
			item, err := compilePattern(alternative, opts.CaseInsensitive)
			if err != nil {
				return compiledRule{}, patterns, fmt.Errorf(
					"%w: pattern %q: %w",
					ErrInvalidPattern,
					rule.Pattern,
					err,
				)
			}

			patterns = append(patterns, item)
		}
	}

	return compiledRule{
		patternStart: uint32(start),         //nolint:gosec // Bounded by maxRules * maxBraceExpansions.
		patternEnd:   uint32(len(patterns)), //nolint:gosec // Bounded by maxRules * maxBraceExpansions.
		action:       rule.Action,
	}, patterns, nil
}

// normalizePatternEscapes converts escaped slashes to structural separators
// and rejects unfinished escapes while preserving every other escape for the compiler.
func normalizePatternEscapes(pattern string) (string, error) {
	if strings.IndexByte(pattern, '\\') < 0 {
		return pattern, nil
	}

	var out strings.Builder

	out.Grow(len(pattern))

	for i := 0; i < len(pattern); {
		r, size := utf8.DecodeRuneInString(pattern[i:])
		if r != '\\' {
			out.WriteString(pattern[i : i+size])

			i += size

			continue
		}

		i += size
		if i == len(pattern) {
			return "", errors.New("dangling escape")
		}

		next, nextSize := utf8.DecodeRuneInString(pattern[i:])
		if next == '/' {
			out.WriteByte('/')
		} else {
			out.WriteByte('\\')
			out.WriteString(pattern[i : i+nextSize])
		}

		i += nextSize
	}

	return out.String(), nil
}

// compilePattern compiles one expanded pattern with its own path flags.
func compilePattern(pattern string, caseInsensitive bool) (compiledPattern, error) {
	anchored := strings.HasPrefix(pattern, "/")
	if anchored {
		pattern = pattern[1:]
	}

	dirOnly := strings.HasSuffix(pattern, "/")
	if dirOnly {
		pattern = pattern[:len(pattern)-1]
	}

	if pattern == "" || strings.Contains(pattern, "//") {
		return compiledPattern{}, errors.New("empty path component")
	}

	components := strings.Split(pattern, "/")
	componentOnly := !anchored && len(components) == 1
	// Adjacent recursive components are one component expression semantically.
	componentCount := 0
	for _, component := range components {
		if isDoubleStarComponent(component) && componentCount > 0 &&
			isDoubleStarComponent(components[componentCount-1]) {
			continue
		}

		components[componentCount] = component
		componentCount++
	}

	components = components[:componentCount]

	for _, component := range components {
		literal, isLiteral := literalComponent(component)
		if isLiteral && (literal == "." || literal == "..") {
			return compiledPattern{}, fmt.Errorf("dot path component %q", literal)
		}
	}

	var body strings.Builder

	leadingDoubleStar := false

	for i, component := range components {
		if isDoubleStarComponent(component) && !componentOnly {
			switch {
			case i == 0 && i < len(components)-1:
				body.WriteString(`(?:[^/]+/)*`)

				leadingDoubleStar = true

			case i == len(components)-1 && i > 0:
				body.WriteString(`(?:/[^/]+)+`)

			case len(components) == 1 && (anchored || !componentOnly):
				body.WriteString(`[^/]+(?:/[^/]+)*`)

			case i > 0:
				body.WriteString(`(?:/[^/]+)*`)

			default:
				return compiledPattern{}, errors.New("invalid recursive wildcard")
			}

			continue
		}

		if i > 0 && !leadingDoubleStar {
			body.WriteByte('/')
		}

		leadingDoubleStar = false

		componentRE, err := compileComponent(component, caseInsensitive)
		if err != nil {
			return compiledPattern{}, err
		}

		body.WriteString(componentRE)
	}

	if body.Len() == 0 {
		return compiledPattern{}, errors.New("empty pattern")
	}

	bodyString := body.String()
	anchoredBody := "^(?:" + bodyString + ")"

	if componentOnly {
		anchoredBody = `(?:^|[\s\S]*/)(?:` + bodyString + `)`
	}

	re, err := regexp.Compile(anchoredBody + "$")
	if err != nil {
		return compiledPattern{}, err
	}

	var descendantRE *regexp.Regexp

	if dirOnly {
		descendantRE, err = regexp.Compile(anchoredBody + `/[\s\S]*$`)
		if err != nil {
			return compiledPattern{}, err
		}
	}

	return compiledPattern{re: re, descendantRE: descendantRE}, nil
}

// matches reports whether a candidate path matches this pattern.
func (p compiledPattern) matches(candidate string, isDir bool) bool {
	if p.descendantRE == nil {
		return p.re.MatchString(candidate)
	}

	return (isDir && p.re.MatchString(candidate)) || p.descendantRE.MatchString(candidate)
}

// compileComponent converts one component glob into a regexp body.
func compileComponent(component string, caseInsensitive bool) (string, error) {
	var out strings.Builder

	for i := 0; i < len(component); {
		r, size := utf8.DecodeRuneInString(component[i:])
		switch r {
		case '\\':
			i += size
			literal, literalSize := utf8.DecodeRuneInString(component[i:])

			if caseInsensitive {
				literal = foldASCIIRune(literal)
			}

			out.WriteString(regexp.QuoteMeta(string(literal)))

			i += literalSize

		case '*':
			for i < len(component) && component[i] == '*' {
				i++
			}

			out.WriteString(`[^/]*`)

		case '?':
			out.WriteString(`[^/]`)

			i += size

		case '[':
			classRE, end, err := compileCharClass(component, i, caseInsensitive)
			if err != nil {
				return "", err
			}

			out.WriteString(classRE)

			i = end

		default:
			if caseInsensitive {
				r = foldASCIIRune(r)
			}

			out.WriteString(regexp.QuoteMeta(string(r)))

			i += size
		}
	}

	return out.String(), nil
}

// literalComponent decodes a component when it contains no glob syntax.
func literalComponent(component string) (string, bool) {
	var out strings.Builder

	for i := 0; i < len(component); {
		r, size := utf8.DecodeRuneInString(component[i:])
		switch r {
		case '\\':
			i += size
			literal, literalSize := utf8.DecodeRuneInString(component[i:])
			out.WriteRune(literal)

			i += literalSize

		case '*', '?', '[':
			return "", false

		default:
			out.WriteRune(r)

			i += size
		}
	}

	return out.String(), true
}

// isDoubleStarComponent reports whether a component is an unescaped run of at least two stars.
func isDoubleStarComponent(component string) bool {
	return len(component) >= 2 && strings.Trim(component, "*") == ""
}

// foldASCIIRune lowercases one ASCII uppercase rune.
func foldASCIIRune(r rune) rune {
	if r >= 'A' && r <= 'Z' {
		return r + ('a' - 'A')
	}

	return r
}
