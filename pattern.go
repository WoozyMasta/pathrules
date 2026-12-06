// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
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

const (
	// patternRegexp selects the RE2 fallback strategy.
	patternRegexp patternKind = iota
	// patternLiteral selects direct equality and boundary checks.
	patternLiteral
	// patternSimpleStar selects single-star component matching.
	patternSimpleStar
	// patternSimpleQuestion selects rune-aware question and single-star matching.
	patternSimpleQuestion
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
	re            *regexp.Regexp // re handles patterns that are not safely specialized.
	text          string         // text stores a literal path or a glob/regexp prefix.
	suffix        string         // suffix is the literal suffix after the simple wildcard.
	prefixTokens  []globToken    // prefixTokens stores rune-aware glob tokens before the star.
	suffixTokens  []globToken    // suffixTokens stores rune-aware glob tokens after the star.
	kind          patternKind    // kind selects a literal, simple-glob, or regexp matcher.
	componentOnly bool           // componentOnly applies a slashless pattern to basenames.
	dirOnly       bool           // dirOnly extends a target to directory descendants.
	hasStar       bool           // hasStar distinguishes variable-width globs from fixed-width question marks.
}

// patternKind identifies the matching strategy for one compiled alternative.
type patternKind uint8

// globToken is one literal rune or a single-code-point question wildcard.
type globToken struct {
	r   rune // r is the literal code point when any is false.
	any bool // any matches one non-separator code point.
}

// compileRule validates and appends one source rule's alternatives.
func compileRule(
	rule Rule,
	opts MatcherOptions,
	patterns []compiledPattern,
	remainingBytes *int,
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

	var groups []braceGroup

	count, size := 1, len(pattern)
	if opts.EnableBraceExpansion && strings.IndexByte(pattern, '{') >= 0 {
		groups, err = findBraceGroups(pattern)
		if err != nil {
			return compiledRule{}, patterns, err
		}

		if len(groups) > 0 {
			count, size, err = braceExpansionSize(pattern, groups)
			if err != nil {
				return compiledRule{}, patterns, err
			}
		}
	}

	start := len(patterns)
	if count > maxCompiledPatterns-start {
		return compiledRule{}, patterns, fmt.Errorf(
			"%w: matcher patterns exceed %d",
			ErrLimitExceeded,
			maxCompiledPatterns,
		)
	}

	if size > *remainingBytes {
		return compiledRule{}, patterns, fmt.Errorf(
			"%w: matcher patterns exceed %d total bytes",
			ErrLimitExceeded,
			maxCompiledPatternBytes,
		)
	}

	*remainingBytes -= size

	alternatives := []string{pattern}
	if len(groups) > 0 {
		alternatives = cartesianExpand(pattern, groups, count)
	}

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

	return compiledRule{
		patternStart: uint32(start),         //nolint:gosec // Bounded by maxCompiledPatterns.
		patternEnd:   uint32(len(patterns)), //nolint:gosec // Bounded by maxCompiledPatterns.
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
	if strings.Contains(pattern, "//") {
		return compiledPattern{}, errors.New("empty path component")
	}

	anchored := strings.HasPrefix(pattern, "/")
	if anchored {
		pattern = pattern[1:]
	}

	dirOnly := strings.HasSuffix(pattern, "/")
	if dirOnly {
		pattern = pattern[:len(pattern)-1]
	}

	if pattern == "" {
		return compiledPattern{}, errors.New("empty path component")
	}

	if literal, ok, err := decodeLiteralPath(pattern); err != nil {
		return compiledPattern{}, err
	} else if ok {
		if caseInsensitive {
			literal = asciiLower(literal)
		}

		return compiledPattern{
			kind:          patternLiteral,
			componentOnly: !anchored && !strings.Contains(pattern, "/"),
			dirOnly:       dirOnly,
			text:          literal,
		}, nil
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

	var (
		simplePrefix       strings.Builder
		simpleSuffix       string
		simplePrefixTokens []globToken
		simpleSuffixTokens []globToken
	)

	starComponents := 0
	simpleStar := true
	simpleHasQuestion := false
	simpleHasStar := false

	for i, component := range components {
		literal, isLiteral := literalComponent(component)
		if isLiteral && (literal == "." || literal == "..") {
			return compiledPattern{}, fmt.Errorf("dot path component %q", literal)
		}

		if i > 0 {
			if starComponents == 0 {
				simplePrefix.WriteByte('/')
			}
		}

		if isLiteral {
			if starComponents == 0 {
				simplePrefix.WriteString(literal)
			}

			continue
		}

		prefix, suffix, prefixTokens, suffixTokens, hasStar, hasQuestion, ok := simpleGlobComponent(component)
		if !ok || starComponents != 0 || i != len(components)-1 {
			simpleStar = false

			continue
		}

		starComponents++
		simpleHasQuestion = hasQuestion
		simpleHasStar = hasStar

		if hasQuestion {
			simplePrefixTokens = append(simplePrefixTokens, literalGlobTokens(simplePrefix.String())...)
			simplePrefixTokens = append(simplePrefixTokens, prefixTokens...)
			simpleSuffixTokens = suffixTokens
		} else {
			simplePrefix.WriteString(prefix)

			simpleSuffix = suffix
		}
	}

	if simpleStar && starComponents == 1 && simpleHasQuestion {
		if caseInsensitive {
			foldGlobTokens(simplePrefixTokens)
			foldGlobTokens(simpleSuffixTokens)
		}

		return compiledPattern{
			kind:          patternSimpleQuestion,
			componentOnly: componentOnly,
			dirOnly:       dirOnly,
			prefixTokens:  simplePrefixTokens,
			suffixTokens:  simpleSuffixTokens,
			hasStar:       simpleHasStar,
		}, nil
	}

	if simpleStar && starComponents == 1 {
		prefix := simplePrefix.String()
		if caseInsensitive {
			prefix = asciiLower(prefix)
			simpleSuffix = asciiLower(simpleSuffix)
		}

		return compiledPattern{
			kind:          patternSimpleStar,
			componentOnly: componentOnly,
			dirOnly:       dirOnly,
			text:          prefix,
			suffix:        simpleSuffix,
		}, nil
	}

	// Keep the separator in the literal prefix so the regexp starts at a component boundary.
	var prefix strings.Builder

	for len(components) > 1 {
		literal, ok := literalComponent(components[0])
		if !ok {
			break
		}

		if caseInsensitive {
			literal = asciiLower(literal)
		}

		prefix.WriteString(literal)
		prefix.WriteByte('/')

		components = components[1:]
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

	start := "^"
	end := "$"

	if componentOnly {
		if dirOnly {
			start = `(?:^|/)`
		} else {
			start = `(?:^|[\s\S]*/)`
		}
	}

	if dirOnly {
		// Match any directory prefix in one pass by ending at its component boundary.
		end = `(?:/|$)`
	}

	re, err := regexp.Compile(start + "(?:" + body.String() + ")" + end)
	if err != nil {
		return compiledPattern{}, err
	}

	return compiledPattern{kind: patternRegexp, dirOnly: dirOnly, re: re, text: prefix.String()}, nil
}

// matches reports whether a candidate path matches this pattern.
func (p *compiledPattern) matches(candidate string, isDir bool) bool {
	if p.kind == patternLiteral && !p.dirOnly {
		if !p.componentOnly {
			return candidate == p.text
		}

		if candidate == p.text {
			return true
		}

		start := len(candidate) - len(p.text)

		return start > 0 && candidate[start-1] == '/' && strings.HasSuffix(candidate, p.text)
	}

	switch p.kind {
	case patternLiteral:
		return p.matchesLiteral(candidate, isDir)

	case patternSimpleStar:
		return p.matchesSimpleStar(candidate, isDir)

	case patternSimpleQuestion:
		return p.matchesSimpleQuestion(candidate, isDir)

	default:
		if p.dirOnly && !isDir {
			end := strings.LastIndexByte(candidate, '/')
			if end < 0 {
				return false
			}

			candidate = candidate[:end]
		}

		if !strings.HasPrefix(candidate, p.text) {
			return false
		}

		return p.re.MatchString(candidate[len(p.text):])
	}
}

// matchesLiteral applies exact and directory-only semantics without building a path prefix.
func (p compiledPattern) matchesLiteral(candidate string, isDir bool) bool {
	if p.componentOnly {
		end := len(candidate)
		if !isDir {
			end = strings.LastIndexByte(candidate, '/')
		}

		for end > 0 {
			start := strings.LastIndexByte(candidate[:end], '/') + 1
			if candidate[start:end] == p.text {
				return true
			}

			if start == 0 {
				break
			}

			end = start - 1
		}

		return false
	}

	if candidate == p.text {
		return isDir
	}

	return len(candidate) > len(p.text) &&
		strings.HasPrefix(candidate, p.text) &&
		candidate[len(p.text)] == '/'
}

// matchesSimpleStar checks a single-star glob using literal prefix and suffix comparisons.
func (p *compiledPattern) matchesSimpleStar(candidate string, isDir bool) bool {
	if !p.dirOnly {
		return p.matchesSimpleStarTarget(candidate)
	}

	if p.componentOnly {
		end := len(candidate)
		if !isDir {
			end = strings.LastIndexByte(candidate, '/')
		}

		for end > 0 {
			start := strings.LastIndexByte(candidate[:end], '/') + 1
			if p.matchesSimpleStarTarget(candidate[start:end]) {
				return true
			}

			if start == 0 {
				break
			}

			end = start - 1
		}

		return false
	}

	end := len(candidate)
	for end > 0 {
		if p.matchesSimpleStarTarget(candidate[:end]) && (end < len(candidate) || isDir) {
			return true
		}

		slash := strings.LastIndexByte(candidate[:end], '/')
		if slash < 0 {
			break
		}

		end = slash
	}

	return false
}

// matchesSimpleStarTarget compares one complete target against a one-star pattern.
func (p *compiledPattern) matchesSimpleStarTarget(candidate string) bool {
	if p.componentOnly {
		candidate = candidate[strings.LastIndexByte(candidate, '/')+1:]
	}

	if len(candidate) < len(p.text)+len(p.suffix) || !strings.HasPrefix(candidate, p.text) {
		return false
	}

	candidate = candidate[len(p.text):]

	if strings.ContainsRune(candidate, '/') ||
		len(candidate) < len(p.suffix) ||
		!strings.HasSuffix(candidate, p.suffix) {
		return false
	}

	return true
}

// matchesSimpleQuestion applies a bounded, rune-aware simple glob to candidate targets.
func (p *compiledPattern) matchesSimpleQuestion(candidate string, isDir bool) bool {
	if !p.dirOnly {
		return p.matchesSimpleQuestionTarget(candidate)
	}

	if p.componentOnly {
		end := len(candidate)
		if !isDir {
			end = strings.LastIndexByte(candidate, '/')
		}

		for end > 0 {
			start := strings.LastIndexByte(candidate[:end], '/') + 1
			if p.matchesSimpleQuestionTarget(candidate[start:end]) {
				return true
			}

			if start == 0 {
				break
			}

			end = start - 1
		}

		return false
	}

	end := len(candidate)
	for end > 0 {
		if p.matchesSimpleQuestionTarget(candidate[:end]) && (end < len(candidate) || isDir) {
			return true
		}

		slash := strings.LastIndexByte(candidate[:end], '/')
		if slash < 0 {
			break
		}

		end = slash
	}

	return false
}

// matchesSimpleQuestionTarget checks one complete path or basename without backtracking.
func (p *compiledPattern) matchesSimpleQuestionTarget(candidate string) bool {
	if p.componentOnly {
		candidate = candidate[strings.LastIndexByte(candidate, '/')+1:]
	}

	prefixEnd, ok := matchGlobPrefix(candidate, p.prefixTokens)
	if !ok {
		return false
	}

	if !p.hasStar {
		return prefixEnd == len(candidate)
	}

	suffixStart, ok := matchGlobSuffix(candidate, p.suffixTokens)
	if !ok || suffixStart < prefixEnd {
		return false
	}

	return !strings.ContainsRune(candidate[prefixEnd:suffixStart], '/')
}

// decodeLiteralPath returns a decoded path when it contains no unescaped glob syntax.
func decodeLiteralPath(pattern string) (string, bool, error) {
	if strings.IndexByte(pattern, '\\') < 0 {
		if strings.ContainsAny(pattern, "*?[") {
			return "", false, nil
		}

		if err := validateLiteralComponents(pattern); err != nil {
			return "", false, err
		}

		return pattern, true, nil
	}

	var decoded strings.Builder

	decoded.Grow(len(pattern))

	for i := 0; i < len(pattern); {
		r, size := utf8.DecodeRuneInString(pattern[i:])
		switch r {
		case '\\':
			i += size
			_, literalSize := utf8.DecodeRuneInString(pattern[i:])
			decoded.WriteString(pattern[i : i+literalSize])

			i += literalSize

		case '*', '?', '[':
			return "", false, nil

		default:
			decoded.WriteString(pattern[i : i+size])

			i += size
		}
	}

	text := decoded.String()
	if err := validateLiteralComponents(text); err != nil {
		return "", false, err
	}

	return text, true, nil
}

// validateLiteralComponents rejects decoded dot components without allocating a slice.
func validateLiteralComponents(pattern string) error {
	for start := 0; start <= len(pattern); {
		end := strings.IndexByte(pattern[start:], '/')
		if end < 0 {
			end = len(pattern)
		} else {
			end += start
		}

		component := pattern[start:end]
		if component == "." || component == ".." {
			return fmt.Errorf("dot path component %q", component)
		}

		if end == len(pattern) {
			break
		}

		start = end + 1
	}

	return nil
}

// matchGlobPrefix matches tokens from the start and returns the consumed byte offset.
func matchGlobPrefix(value string, tokens []globToken) (int, bool) {
	originalLength := len(value)
	for _, token := range tokens {
		if value == "" {
			return 0, false
		}

		r, size := utf8.DecodeRuneInString(value)
		if token.any {
			if r == '/' {
				return 0, false
			}
		} else if r != token.r {
			return 0, false
		}

		value = value[size:]
	}

	return originalLength - len(value), true
}

// matchGlobSuffix matches tokens from the end and returns their starting byte offset.
func matchGlobSuffix(value string, tokens []globToken) (int, bool) {
	end := len(value)
	for i := range slices.Backward(tokens) {
		if end == 0 {
			return 0, false
		}

		r, size := utf8.DecodeLastRuneInString(value[:end])
		if tokens[i].any {
			if r == '/' {
				return 0, false
			}
		} else if r != tokens[i].r {
			return 0, false
		}

		end -= size
	}

	return end, true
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
	if !strings.ContainsAny(component, "\\*?[") {
		return component, true
	}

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

// simpleGlobComponent recognizes a component with one optional star and question wildcards.
func simpleGlobComponent(
	component string,
) (string, string, []globToken, []globToken, bool, bool, bool) {
	var (
		prefixText   strings.Builder
		suffixText   strings.Builder
		prefixTokens []globToken
		suffixTokens []globToken
	)

	currentText := &prefixText
	currentTokens := &prefixTokens
	foundStar := false
	foundQuestion := false

	for i := 0; i < len(component); {
		r, size := utf8.DecodeRuneInString(component[i:])
		switch r {
		case '\\':
			i += size
			literal, literalSize := utf8.DecodeRuneInString(component[i:])
			currentText.WriteRune(literal)

			if foundQuestion {
				*currentTokens = append(*currentTokens, globToken{r: literal})
			}

			i += literalSize

		case '*':
			if foundStar {
				return "", "", nil, nil, false, false, false
			}

			foundStar = true
			currentText = &suffixText
			currentTokens = &suffixTokens
			i += size

		case '?':
			if !foundQuestion {
				prefixTokens = literalGlobTokens(prefixText.String())
				suffixTokens = literalGlobTokens(suffixText.String())
			}

			foundQuestion = true

			*currentTokens = append(*currentTokens, globToken{any: true})
			i += size

		case '[':
			return "", "", nil, nil, false, false, false

		default:
			currentText.WriteString(component[i : i+size])

			if foundQuestion {
				*currentTokens = append(*currentTokens, globToken{r: r})
			}

			i += size
		}
	}

	return prefixText.String(), suffixText.String(), prefixTokens, suffixTokens,
		foundStar, foundQuestion, foundStar || foundQuestion
}

// literalGlobTokens converts a decoded literal prefix into rune tokens.
func literalGlobTokens(value string) []globToken {
	tokens := make([]globToken, 0, utf8.RuneCountInString(value))
	for _, r := range value {
		tokens = append(tokens, globToken{r: r})
	}

	return tokens
}

// foldGlobTokens applies the Matcher's ASCII-only case folding to literal tokens.
func foldGlobTokens(tokens []globToken) {
	for i := range tokens {
		if !tokens[i].any {
			tokens[i].r = foldASCIIRune(tokens[i].r)
		}
	}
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
