// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// QuotePattern escapes a literal canonical virtual path for direct Rule construction.
func QuotePattern(path string) (string, error) {
	if err := validateCandidate(path); err != nil {
		return "", err
	}

	if len(path) > maxPatternBytes {
		return "", fmt.Errorf("%w: quoted pattern exceeds %d bytes", ErrLimitExceeded, maxPatternBytes)
	}

	quoted := escapePatternLiteral(path)
	if len(quoted) > maxPatternBytes {
		return "", fmt.Errorf("%w: quoted pattern exceeds %d bytes", ErrLimitExceeded, maxPatternBytes)
	}

	return quoted, nil
}

// ExtensionRules builds ordered include or exclude rules from literal suffixes.
func ExtensionRules(exts []string, action Action) ([]Rule, error) {
	if !action.valid() {
		return nil, fmt.Errorf("%w: unsupported extension action %d", ErrInvalidRule, action)
	}

	rules := make([]Rule, 0, min(len(exts), 16))
	for i, raw := range exts {
		if !utf8.ValidString(raw) || strings.IndexByte(raw, 0) >= 0 {
			return nil, fmt.Errorf("extension %d: %w: invalid UTF-8 or NUL", i, ErrInvalidRule)
		}

		ext := strings.TrimSpace(raw)
		if ext == "" {
			continue
		}

		switch {
		case strings.HasPrefix(ext, "*."):
			ext = ext[2:]

		case strings.HasPrefix(ext, "."):
			ext = ext[1:]
		}

		if ext == "" || ext == "." || ext == ".." || strings.Contains(ext, "/") {
			return nil, fmt.Errorf("extension %d (%q): %w: invalid suffix", i, raw, ErrInvalidRule)
		}

		if len(ext) > maxPatternBytes-2 {
			return nil, fmt.Errorf(
				"extension %d (%q): %w: pattern exceeds %d bytes",
				i,
				raw,
				ErrLimitExceeded,
				maxPatternBytes,
			)
		}

		pattern := "*." + escapePatternLiteral(ext)
		if len(pattern) > maxPatternBytes {
			return nil, fmt.Errorf(
				"extension %d (%q): %w: pattern exceeds %d bytes",
				i,
				raw,
				ErrLimitExceeded,
				maxPatternBytes,
			)
		}

		if len(rules) == maxRules {
			return nil, fmt.Errorf("extension %d: %w: rule count exceeds %d", i, ErrLimitExceeded, maxRules)
		}

		rules = append(rules, Rule{
			Action:  action,
			Pattern: pattern,
		})
	}

	return rules, nil
}

// escapePatternLiteral quotes every metacharacter that can change pattern semantics.
func escapePatternLiteral(value string) string {
	var out strings.Builder

	out.Grow(len(value))

	for i := 0; i < len(value); {
		r, size := utf8.DecodeRuneInString(value[i:])
		if strings.ContainsRune(`\*?[]{},`, r) {
			out.WriteByte('\\')
		}

		out.WriteString(value[i : i+size])

		i += size
	}

	return out.String()
}
