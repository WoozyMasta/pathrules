// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import "errors"

// Sentinel errors for pathrules operations.
var (
	// ErrInvalidRule indicates malformed or unsupported rule input.
	ErrInvalidRule = errors.New("invalid rule")
	// ErrInvalidPattern indicates malformed or unsupported rule pattern.
	ErrInvalidPattern = errors.New("invalid pattern")
	// ErrInvalidParseOptions indicates conflicting or unsupported ParseOptions values.
	ErrInvalidParseOptions = errors.New("invalid parse options")
	// ErrInvalidRulesFileName indicates invalid provider rules file name.
	ErrInvalidRulesFileName = errors.New("invalid rules file name")
	// ErrInvalidEntryName indicates invalid directory entry input for batch APIs.
	ErrInvalidEntryName = errors.New("invalid entry name")
	// ErrInvalidPath indicates a non-canonical or invalid virtual path.
	ErrInvalidPath = errors.New("invalid path")
	// ErrInvalidMatcherOptions indicates unsupported matcher configuration.
	ErrInvalidMatcherOptions = errors.New("invalid matcher options")
	// ErrInvalidProviderOptions indicates unsupported Provider configuration.
	ErrInvalidProviderOptions = errors.New("invalid provider options")
	// ErrLimitExceeded indicates that a fixed parser or compiler resource limit was exceeded.
	ErrLimitExceeded = errors.New("limit exceeded")
	// ErrNilProvider indicates a nil Provider receiver.
	ErrNilProvider = errors.New("provider is nil")
	// ErrPathOutsideRoot indicates path traversal or non-relative input path.
	ErrPathOutsideRoot = errors.New("path is outside provider root")
	// ErrRulesPathOutsideRoot indicates resolved rules file path escaped provider root.
	ErrRulesPathOutsideRoot = errors.New("rules file path is outside provider root")
)
