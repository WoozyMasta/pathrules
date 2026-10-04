// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"reflect"
	"strings"
	"testing"
)

// TestExpandBraces verifies valid alternations preserve source order.
func TestExpandBraces(t *testing.T) {
	t.Parallel()

	tests := []struct {
		pattern string
		want    []string
	}{
		{"plain", []string{"plain"}},
		{"*.{md,txt}", []string{"*.md", "*.txt"}},
		{"README{,.md}", []string{"README", "README.md"}},
		{"{a,b}-{x,y}", []string{"a-x", "a-y", "b-x", "b-y"}},
		{"a/{b,c}/d", []string{"a/b/d", "a/c/d"}},
		{`foo\{bar\}.txt`, []string{`foo\{bar\}.txt`}},
		{`{a\,b,c}`, []string{`a\,b`, "c"}},
		{"path/[{,}]file", []string{"path/[{,}]file"}},
	}
	for _, test := range tests {
		got, err := expandBraces(test.pattern)
		if err != nil || !reflect.DeepEqual(got, test.want) {
			t.Errorf("expandBraces(%q)=(%v, %v), want %v", test.pattern, got, err, test.want)
		}
	}
}

// TestExpandBracesRejectsMalformedGroups verifies strict brace grammar errors.
func TestExpandBracesRejectsMalformedGroups(t *testing.T) {
	t.Parallel()

	for _, pattern := range []string{
		"foo{bar}", "foo{}", "foo{,}", "foo{bar", "foo.{md,{adoc,txt}}", "foo[",
	} {
		if _, err := expandBraces(pattern); !errors.Is(err, ErrInvalidPattern) {
			t.Errorf("expandBraces(%q) error=%v, want ErrInvalidPattern", pattern, err)
		}
	}
}

// TestExpandBracesLimitsBeforeMaterializing verifies caps are applied before expansion.
func TestExpandBracesLimitsBeforeMaterializing(t *testing.T) {
	t.Parallel()

	group := "{a,b,c,d,e,f,g,h,i,j}"
	if _, err := expandBraces(group + group + group); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("expansion count error=%v, want ErrLimitExceeded", err)
	}

	var large strings.Builder

	for range 8 {
		large.WriteByte('{')
		large.WriteString(strings.Repeat("a", 4_000))
		large.WriteByte(',')
		large.WriteString(strings.Repeat("b", 4_000))
		large.WriteByte('}')
	}

	if _, err := expandBraces(large.String()); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("expanded byte limit error=%v, want ErrLimitExceeded", err)
	}
}
