// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// maxBraceExpansions caps alternatives produced by one source rule.
const maxBraceExpansions = 256

// braceGroup is one parsed top-level brace alternation.
type braceGroup struct {
	alts  []string
	start int
	end   int
}

// expandBraces expands top-level brace alternations while preserving source order.
func expandBraces(pattern string) ([]string, error) {
	groups, err := findBraceGroups(pattern)
	if err != nil {
		return nil, err
	}

	if len(groups) == 0 {
		return []string{pattern}, nil
	}

	total, _, err := braceExpansionSize(pattern, groups)
	if err != nil {
		return nil, err
	}

	return cartesianExpand(pattern, groups, total), nil
}

// braceExpansionSize validates per-rule limits before allocating expanded text.
func braceExpansionSize(pattern string, groups []braceGroup) (count, size int, err error) {
	count = 1
	for _, group := range groups {
		if len(group.alts) > maxBraceExpansions/count {
			return 0, 0, fmt.Errorf("%w: brace alternatives exceed %d", ErrLimitExceeded, maxBraceExpansions)
		}

		count *= len(group.alts)
	}

	size = expandedBytes(pattern, groups, count)
	if size > maxExpandedPatternBytes {
		return 0, 0, fmt.Errorf(
			"%w: expanded patterns exceed %d total bytes",
			ErrLimitExceeded,
			maxExpandedPatternBytes,
		)
	}

	return count, size, nil
}

// expandedBytes computes the total expanded size without materializing alternatives.
func expandedBytes(pattern string, groups []braceGroup, total int) int {
	baseBytes := len(pattern)
	maxBytesPerPattern := len(pattern)

	for _, group := range groups {
		baseBytes -= group.end + 1 - group.start
		maxAlternative := 0

		for _, alternative := range group.alts {
			maxAlternative = max(maxAlternative, len(alternative))
		}

		maxBytesPerPattern += maxAlternative - (group.end + 1 - group.start)
	}

	if maxBytesPerPattern > maxPatternBytes {
		return maxExpandedPatternBytes + 1
	}

	bytesPerAlternative := baseBytes * total
	for _, group := range groups {
		groupFactor := total / len(group.alts)
		for _, alternative := range group.alts {
			if len(alternative) > (maxExpandedPatternBytes-bytesPerAlternative)/groupFactor {
				return maxExpandedPatternBytes + 1
			}

			bytesPerAlternative += len(alternative) * groupFactor
		}
	}

	return bytesPerAlternative
}

// findBraceGroups scans groups and skips escaped runes and character classes.
func findBraceGroups(pattern string) ([]braceGroup, error) {
	var groups []braceGroup

	for i := 0; i < len(pattern); {
		switch pattern[i] {
		case '\\':
			i = skipEscaped(pattern, i)

		case '[':
			end := findCharClassEnd(pattern, i)
			if end < 0 {
				return nil, fmt.Errorf("%w: unclosed character class", ErrInvalidPattern)
			}

			i = end + 1

		case '{':
			group, next, err := parseBraceGroup(pattern, i)
			if err != nil {
				return nil, err
			}

			groups = append(groups, group)
			i = next

		default:
			_, size := utf8.DecodeRuneInString(pattern[i:])
			i += size
		}
	}

	return groups, nil
}

// parseBraceGroup parses one complete non-nested group beginning at start.
func parseBraceGroup(pattern string, start int) (braceGroup, int, error) {
	var alternatives []string

	altStart := start + 1

	for i := altStart; i < len(pattern); {
		switch pattern[i] {
		case '\\':
			i = skipEscaped(pattern, i)

		case '[':
			end := findCharClassEnd(pattern, i)
			if end < 0 {
				return braceGroup{}, 0, fmt.Errorf("%w: unclosed character class", ErrInvalidPattern)
			}

			i = end + 1

		case '{':
			return braceGroup{}, 0, fmt.Errorf("%w: nested brace groups are unsupported", ErrInvalidPattern)

		case ',':
			alternatives = append(alternatives, pattern[altStart:i])
			i++
			altStart = i

		case '}':
			alternatives = append(alternatives, pattern[altStart:i])
			if len(alternatives) < 2 {
				return braceGroup{}, 0, fmt.Errorf("%w: brace group needs at least two alternatives", ErrInvalidPattern)
			}

			allEmpty := true

			for _, alternative := range alternatives {
				if alternative != "" {
					allEmpty = false

					break
				}
			}

			if allEmpty {
				return braceGroup{}, 0, fmt.Errorf("%w: brace alternatives cannot all be empty", ErrInvalidPattern)
			}

			return braceGroup{alts: alternatives, start: start, end: i}, i + 1, nil

		default:
			_, size := utf8.DecodeRuneInString(pattern[i:])
			i += size
		}
	}

	return braceGroup{}, 0, fmt.Errorf("%w: unterminated brace group", ErrInvalidPattern)
}

// skipEscaped returns the byte after the rune escaped at i.
func skipEscaped(pattern string, i int) int {
	if i+1 >= len(pattern) {
		return i + 1
	}

	_, size := utf8.DecodeRuneInString(pattern[i+1:])

	return i + 1 + size
}

// cartesianExpand materializes alternatives after their bounds are validated.
func cartesianExpand(pattern string, groups []braceGroup, total int) []string {
	results := make([]string, total)
	indices := make([]int, len(groups))

	for n := range results {
		var builder strings.Builder

		previous := 0

		for groupIndex, group := range groups {
			builder.WriteString(pattern[previous:group.start])
			builder.WriteString(group.alts[indices[groupIndex]])

			previous = group.end + 1
		}

		builder.WriteString(pattern[previous:])

		results[n] = builder.String()

		for i := len(groups) - 1; i >= 0; i-- {
			indices[i]++
			if indices[i] < len(groups[i].alts) {
				break
			}

			indices[i] = 0
		}
	}

	return results
}
