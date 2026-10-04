// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"io/fs"
	"strings"
	"unicode/utf8"
)

// validateCandidate validates a canonical root-relative virtual path.
func validateCandidate(candidate string) error {
	if candidate == "." ||
		!fs.ValidPath(candidate) ||
		strings.IndexByte(candidate, 0) >= 0 ||
		!utf8.ValidString(candidate) {
		return ErrInvalidPath
	}

	return nil
}

// asciiLower converts only ASCII A-Z to a-z and leaves all other bytes unchanged.
func asciiLower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 'A' && s[i] <= 'Z' {
			b := []byte(s)
			for j := i; j < len(b); j++ {
				if b[j] >= 'A' && b[j] <= 'Z' {
					b[j] += 'a' - 'A'
				}
			}

			return string(b)
		}
	}

	return s
}
