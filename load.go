// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"fmt"
	"os"
	"strings"
	"unicode/utf8"
)

// LoadRulesFile reads and parses rules from a file according to opts.
func LoadRulesFile(path string, opts ParseOptions) ([]Rule, error) {
	if !utf8.ValidString(path) || strings.IndexByte(path, 0) >= 0 {
		return nil, fmt.Errorf("rules file %q: %w", path, ErrInvalidPath)
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open rules file %q: %w", path, err)
	}

	defer func() { _ = f.Close() }()

	rules, err := ParseRules(f, opts)
	if err != nil {
		return nil, fmt.Errorf("parse rules file %q: %w", path, err)
	}

	return rules, nil
}

// LoadRulesFiles reads and merges rules from files in the given order, using opts for every file.
//
// Returned rules preserve file order and rule order inside each file.
func LoadRulesFiles(opts ParseOptions, paths ...string) ([]Rule, error) {
	out := make([]Rule, 0, len(paths)*8)
	for _, path := range paths {
		rules, err := LoadRulesFile(path, opts)
		if err != nil {
			return nil, err
		}

		if len(rules) > maxRules-len(out) {
			return nil, fmt.Errorf("%w: combined rule count exceeds %d", ErrLimitExceeded, maxRules)
		}

		out = append(out, rules...)
	}

	return out, nil
}
