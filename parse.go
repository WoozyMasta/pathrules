// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

const (
	// maxRulesSourceBytes bounds raw rules data, including comments and terminators.
	maxRulesSourceBytes = 4 << 20
	// maxRuleLineBytes bounds a physical rule line before line-ending removal.
	maxRuleLineBytes = 64 << 10
)

// ParseOptions controls ParseRules line-parsing semantics.
type ParseOptions struct {
	// CommentPrefix marks whole-line comments at column zero.
	CommentPrefix string `json:"comment_prefix,omitempty" yaml:"comment_prefix,omitempty"`

	// NegationPrefix marks rules using NegatedAction.
	NegationPrefix string `json:"negation_prefix,omitempty" yaml:"negation_prefix,omitempty"`

	// PlainAction is applied to plain rules; zero defaults to ActionExclude.
	PlainAction Action `json:"plain_action,omitempty" yaml:"plain_action,omitempty"`

	// NegatedAction is applied to negated rules; zero defaults to ActionInclude.
	NegatedAction Action `json:"negated_action,omitempty" yaml:"negated_action,omitempty"`

	// DisableNegation treats NegationPrefix as literal pattern text.
	DisableNegation bool `json:"disable_negation,omitempty" yaml:"disable_negation,omitempty"`

	// KeepTrailingSpaces preserves trailing ASCII spaces in pattern lines.
	KeepTrailingSpaces bool `json:"keep_trailing_spaces,omitempty" yaml:"keep_trailing_spaces,omitempty"`
}

// applyDefaults fills zero-valued options with defaults.
func (opts *ParseOptions) applyDefaults() {
	if opts.PlainAction == ActionUnknown {
		opts.PlainAction = ActionExclude
	}

	if opts.NegatedAction == ActionUnknown {
		opts.NegatedAction = ActionInclude
	}

	if opts.CommentPrefix == "" {
		opts.CommentPrefix = "#"
	}

	if opts.NegationPrefix == "" {
		opts.NegationPrefix = "!"
	}
}

// validate rejects prefixes and actions that make line parsing ambiguous.
func (opts ParseOptions) validate() error {
	for _, item := range [...]struct {
		name   string
		prefix string
	}{
		{name: "comment", prefix: opts.CommentPrefix},
		{name: "negation", prefix: opts.NegationPrefix},
	} {
		name, prefix := item.name, item.prefix
		if prefix == "" || !utf8.ValidString(prefix) || strings.IndexByte(prefix, 0) >= 0 ||
			strings.ContainsAny(prefix, "\r\n") || strings.HasPrefix(prefix, `\`) {
			return fmt.Errorf("%w: invalid %s prefix", ErrInvalidParseOptions, name)
		}
	}

	if !opts.PlainAction.valid() || !opts.NegatedAction.valid() {
		return fmt.Errorf("%w: unsupported plain or negated action", ErrInvalidParseOptions)
	}

	if !opts.DisableNegation && (strings.HasPrefix(opts.CommentPrefix, opts.NegationPrefix) ||
		strings.HasPrefix(opts.NegationPrefix, opts.CommentPrefix)) {
		return fmt.Errorf("%w: comment and negation prefixes overlap", ErrInvalidParseOptions)
	}

	return nil
}

// ParseRules parses rule-file lines without compiling pattern syntax.
func ParseRules(r io.Reader, opts ParseOptions) ([]Rule, error) {
	opts.applyDefaults()

	if err := opts.validate(); err != nil {
		return nil, err
	}

	if r == nil {
		return nil, fmt.Errorf("read rules: %w", ErrInvalidRule)
	}

	reader := bufio.NewReaderSize(r, 4<<10)
	rules := make([]Rule, 0, 16)
	lineNumber := 0
	totalBytes := 0

	var lineScratch []byte

	pendingLine := false

	for {
		fragment, readErr := reader.ReadSlice('\n')
		if len(fragment) == 0 && readErr == io.EOF && !pendingLine {
			break
		}

		if readErr != nil && readErr != io.EOF && !errors.Is(readErr, bufio.ErrBufferFull) {
			return nil, fmt.Errorf("read rules: %w", readErr)
		}

		if len(fragment) > maxRulesSourceBytes-totalBytes {
			return nil, fmt.Errorf("%w: rules source exceeds %d bytes", ErrLimitExceeded, maxRulesSourceBytes)
		}

		totalBytes += len(fragment)
		terminated := len(fragment) > 0 && fragment[len(fragment)-1] == '\n'
		part := fragment

		if terminated {
			part = part[:len(part)-1]
		}

		bufferedLine := pendingLine || errors.Is(readErr, bufio.ErrBufferFull)
		raw := part

		if bufferedLine {
			// One extra byte may be the CR in an exact-limit CRLF line.
			if len(lineScratch)+len(part) > maxRuleLineBytes+1 {
				return nil, fmt.Errorf(
					"line %d: %w: line exceeds %d bytes",
					lineNumber+1,
					ErrLimitExceeded,
					maxRuleLineBytes,
				)
			}

			lineScratch = append(lineScratch, part...)
			raw = lineScratch

			if !terminated && readErr != io.EOF {
				pendingLine = true

				continue
			}
		}

		if terminated && len(raw) > 0 && raw[len(raw)-1] == '\r' {
			raw = raw[:len(raw)-1]
		}

		if len(raw) > maxRuleLineBytes {
			return nil, fmt.Errorf(
				"line %d: %w: line exceeds %d bytes",
				lineNumber+1,
				ErrLimitExceeded,
				maxRuleLineBytes,
			)
		}

		lineNumber++

		rule, keep, err := parseRuleLine(string(raw), opts, lineNumber == 1, lineNumber)
		if err != nil {
			return nil, err
		}

		if keep {
			rules = append(rules, rule)
			if len(rules) > maxRules {
				return nil, fmt.Errorf("line %d: %w: rules count exceeds %d", lineNumber, ErrLimitExceeded, maxRules)
			}
		}

		lineScratch = lineScratch[:0]
		pendingLine = false

		if readErr == io.EOF {
			break
		}
	}

	return rules, nil
}

// ParseRulesString parses rules from string input according to opts.
func ParseRulesString(src string, opts ParseOptions) ([]Rule, error) {
	return ParseRules(strings.NewReader(src), opts)
}

// ParseRulesLines parses a structured source where each element is one physical rule line.
func ParseRulesLines(lines []string, opts ParseOptions) ([]Rule, error) {
	opts.applyDefaults()

	if err := opts.validate(); err != nil {
		return nil, err
	}

	rules := make([]Rule, 0, min(len(lines), 16))
	totalBytes := 0

	for i, line := range lines {
		lineNumber := i + 1
		if len(line) > maxRuleLineBytes {
			return nil, fmt.Errorf(
				"line %d: %w: line exceeds %d bytes",
				lineNumber,
				ErrLimitExceeded,
				maxRuleLineBytes,
			)
		}

		if i > 0 {
			if totalBytes == maxRulesSourceBytes {
				return nil, fmt.Errorf(
					"line %d: %w: rules source exceeds %d bytes",
					lineNumber,
					ErrLimitExceeded,
					maxRulesSourceBytes,
				)
			}

			totalBytes++
		}

		if len(line) > maxRulesSourceBytes-totalBytes {
			return nil, fmt.Errorf(
				"line %d: %w: rules source exceeds %d bytes",
				lineNumber,
				ErrLimitExceeded,
				maxRulesSourceBytes,
			)
		}

		totalBytes += len(line)
		if strings.ContainsAny(line, "\r\n") {
			return nil, fmt.Errorf(
				"line %d: %w: structured rule line contains CR or LF",
				lineNumber, ErrInvalidRule,
			)
		}

		rule, keep, err := parseRuleLine(line, opts, i == 0, lineNumber)
		if err != nil {
			return nil, err
		}

		if !keep {
			continue
		}

		if len(rules) == maxRules {
			return nil, fmt.Errorf(
				"line %d: %w: rules count exceeds %d",
				lineNumber, ErrLimitExceeded, maxRules,
			)
		}

		rules = append(rules, rule)
	}

	return rules, nil
}

// parseRuleLine applies validated line-syntax options to one physical source line.
func parseRuleLine(raw string, opts ParseOptions, firstLine bool, lineNumber int) (Rule, bool, error) {
	if len(raw) > maxRuleLineBytes {
		return Rule{}, false, fmt.Errorf(
			"line %d: %w: line exceeds %d bytes",
			lineNumber,
			ErrLimitExceeded,
			maxRuleLineBytes,
		)
	}

	if !utf8.ValidString(raw) || strings.IndexByte(raw, 0) >= 0 {
		return Rule{}, false, fmt.Errorf(
			"line %d: %w: line must be valid UTF-8 without NUL",
			lineNumber,
			ErrInvalidRule,
		)
	}

	if firstLine {
		raw = strings.TrimPrefix(raw, "\uFEFF")
	}

	if !opts.KeepTrailingSpaces {
		raw = trimTrailingSpaces(raw)
	}

	if raw == "" || strings.HasPrefix(raw, opts.CommentPrefix) {
		return Rule{}, false, nil
	}

	action := opts.PlainAction
	if !opts.DisableNegation && strings.HasPrefix(raw, opts.NegationPrefix) {
		action = opts.NegatedAction
		raw = raw[len(opts.NegationPrefix):]

		if raw == "" {
			return Rule{}, false, fmt.Errorf("line %d: %w: bare negation prefix", lineNumber, ErrInvalidRule)
		}
	}

	return Rule{Action: action, Pattern: raw}, true, nil
}

// trimTrailingSpaces removes unescaped ASCII spaces while retaining escape bytes.
func trimTrailingSpaces(line string) string {
	for len(line) > 0 && line[len(line)-1] == ' ' {
		backslashes := 0
		for i := len(line) - 2; i >= 0 && line[i] == '\\'; i-- {
			backslashes++
		}

		if backslashes%2 != 0 {
			break
		}

		line = line[:len(line)-1]
	}

	return line
}
