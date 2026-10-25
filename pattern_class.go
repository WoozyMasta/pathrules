// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// escapedHyphenToken marks an escaped hyphen that cannot act as a range operator.
const escapedHyphenToken = "\x00"

// posixClasses contains C-locale ASCII character-class definitions.
var posixClasses = map[string][]runeRange{
	"alnum":  {{'0', '9'}, {'A', 'Z'}, {'a', 'z'}},
	"alpha":  {{'A', 'Z'}, {'a', 'z'}},
	"blank":  {{'\t', '\t'}, {' ', ' '}},
	"cntrl":  {{0, 0x1f}, {0x7f, 0x7f}},
	"digit":  {{'0', '9'}},
	"graph":  {{'!', '~'}},
	"lower":  {{'a', 'z'}},
	"print":  {{' ', '~'}},
	"punct":  {{'!', '/'}, {':', '@'}, {'[', '`'}, {'{', '~'}},
	"space":  {{'\t', '\r'}, {' ', ' '}},
	"upper":  {{'A', 'Z'}},
	"xdigit": {{'0', '9'}, {'A', 'F'}, {'a', 'f'}},
}

// runeRange is an inclusive Unicode code-point interval.
type runeRange struct {
	start rune // start is the inclusive first code point.
	end   rune // end is the inclusive last code point.
}

// classToken is one literal code point or POSIX class in a glob bracket expression.
type classToken struct {
	class string // class is a POSIX class name or the escaped-hyphen marker.
	r     rune   // r is the literal code point when class is empty or escapedHyphenToken.
}

// findCharClassEnd returns the byte offset of a class's closing bracket.
func findCharClassEnd(pattern string, start int) int {
	if start < 0 || start >= len(pattern) || pattern[start] != '[' {
		return -1
	}

	i := start + 1
	if i < len(pattern) && (pattern[i] == '!' || pattern[i] == '^') {
		i++
	}

	if i < len(pattern) && pattern[i] == ']' {
		i++
	}

	inPOSIXClass := false

	for i < len(pattern) {
		if pattern[i] == '\\' {
			i++
			if i < len(pattern) {
				_, size := utf8.DecodeRuneInString(pattern[i:])
				i += size
			}

			continue
		}

		if !inPOSIXClass && i+1 < len(pattern) && pattern[i] == '[' && pattern[i+1] == ':' {
			inPOSIXClass = true
			i += 2

			continue
		}

		if inPOSIXClass && i+1 < len(pattern) && pattern[i] == ':' && pattern[i+1] == ']' {
			inPOSIXClass = false
			i += 2

			continue
		}

		if pattern[i] == ']' {
			return i
		}

		_, size := utf8.DecodeRuneInString(pattern[i:])
		i += size
	}

	return -1
}

// compileCharClass parses one glob class and returns its RE2 representation.
func compileCharClass(pattern string, start int, caseInsensitive bool) (string, int, error) {
	end := findCharClassEnd(pattern, start)
	if end < 0 {
		return "", start, errors.New("unclosed character class")
	}

	content := pattern[start+1 : end]
	negated := false

	if strings.HasPrefix(content, "!") || strings.HasPrefix(content, "^") {
		negated = true
		content = content[1:]
	}

	tokens, err := parseClassTokens(content)
	if err != nil {
		return "", start, err
	}

	if len(tokens) == 0 {
		return "", start, errors.New("empty character class")
	}

	ranges, err := classRanges(tokens)
	if err != nil {
		return "", start, err
	}

	if caseInsensitive {
		ranges = asciiClassClosure(ranges)
	}

	ranges = withoutSlash(ranges)

	if len(ranges) == 0 && !negated {
		return `a^`, end + 1, nil
	}

	var out strings.Builder

	out.WriteByte('[')

	if negated {
		out.WriteByte('^')
	}

	for _, item := range ranges {
		out.WriteString(`\x{`)
		out.WriteString(strconv.FormatInt(int64(item.start), 16))
		out.WriteByte('}')

		if item.end != item.start {
			out.WriteByte('-')
			out.WriteString(`\x{`)
			out.WriteString(strconv.FormatInt(int64(item.end), 16))
			out.WriteByte('}')
		}
	}

	if negated {
		out.WriteString(`\x{2f}`)
	}

	out.WriteByte(']')

	return out.String(), end + 1, nil
}

// parseClassTokens parses escaped runes and POSIX class names.
func parseClassTokens(content string) ([]classToken, error) {
	tokens := make([]classToken, 0, utf8.RuneCountInString(content))
	for i := 0; i < len(content); {
		if i+1 < len(content) && content[i] == '[' && content[i+1] == ':' {
			end := strings.Index(content[i+2:], ":]")
			if end < 0 {
				return nil, errors.New("unterminated POSIX character class")
			}

			name := content[i+2 : i+2+end]
			tokens = append(tokens, classToken{class: name})
			i += end + 4

			continue
		}

		r, size := utf8.DecodeRuneInString(content[i:])
		if r == '\\' {
			i += size
			if i == len(content) {
				return nil, errors.New("dangling escape in character class")
			}

			r, size = utf8.DecodeRuneInString(content[i:])
			class := ""

			if r == '-' {
				class = escapedHyphenToken
			}

			tokens = append(tokens, classToken{class: class, r: r})
			i += size

			continue
		}

		tokens = append(tokens, classToken{r: r})
		i += size
	}

	return tokens, nil
}

// classRanges maps class tokens to inclusive Unicode ranges.
func classRanges(tokens []classToken) ([]runeRange, error) {
	ranges := make([]runeRange, 0, len(tokens))
	for i := 0; i < len(tokens); {
		if tokens[i].class == escapedHyphenToken {
			ranges = append(ranges, runeRange{start: tokens[i].r, end: tokens[i].r})
			i++

			continue
		}

		if tokens[i].class != "" {
			if i+1 < len(tokens) && tokens[i+1].class == "" && tokens[i+1].r == '-' {
				return nil, errors.New("POSIX class cannot be a range endpoint")
			}

			class, ok := posixClasses[tokens[i].class]
			if !ok {
				return nil, fmt.Errorf("unknown POSIX character class %q", tokens[i].class)
			}

			ranges = append(ranges, class...)
			i++

			continue
		}

		if tokens[i].r == '/' {
			return nil, errors.New("slash is not allowed in a character class")
		}

		if i+2 < len(tokens) && tokens[i+1].class == "" && tokens[i+1].r == '-' && tokens[i+2].class != "" {
			return nil, errors.New("POSIX class cannot be a range endpoint")
		}

		if i+2 < len(tokens) && tokens[i+1].class == "" && tokens[i+1].r == '-' && tokens[i+2].class == "" {
			if tokens[i+2].r == '/' {
				return nil, errors.New("slash is not allowed as a range endpoint")
			}

			if tokens[i].r > tokens[i+2].r {
				return nil, fmt.Errorf("reversed character range %q-%q", tokens[i].r, tokens[i+2].r)
			}

			ranges = append(ranges, runeRange{start: tokens[i].r, end: tokens[i+2].r})
			i += 3

			continue
		}

		ranges = append(ranges, runeRange{start: tokens[i].r, end: tokens[i].r})
		i++
	}

	return ranges, nil
}

// asciiClassClosure adds the ASCII case-equivalence closure without changing non-ASCII ranges.
func asciiClassClosure(ranges []runeRange) []runeRange {
	closed := append([]runeRange(nil), ranges...)
	for _, item := range ranges {
		for _, pair := range [][2]rune{{'A', 'Z'}, {'a', 'z'}} {
			start := max(item.start, pair[0])
			end := min(item.end, pair[1])

			if start > end {
				continue
			}

			if pair[0] == 'A' {
				closed = append(closed, runeRange{start: start + ('a' - 'A'), end: end + ('a' - 'A')})
			} else {
				closed = append(closed, runeRange{start: start - ('a' - 'A'), end: end - ('a' - 'A')})
			}
		}
	}

	return closed
}

// withoutSlash removes slash from every range because separators are structural.
func withoutSlash(ranges []runeRange) []runeRange {
	result := make([]runeRange, 0, len(ranges)+1)
	for _, item := range ranges {
		if item.end < '/' || item.start > '/' {
			result = append(result, item)

			continue
		}

		if item.start < '/' {
			result = append(result, runeRange{start: item.start, end: '/' - 1})
		}

		if item.end > '/' {
			result = append(result, runeRange{start: '/' + 1, end: item.end})
		}
	}

	return result
}
