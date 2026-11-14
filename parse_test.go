// SPDX-License-Identifier: MIT
// SPDX-FileCopyrightText: 2026 WoozyMasta
// Source: https://github.com/woozymasta/pathrules

package pathrules

import (
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

// chunkReader restricts each read to exercise fragmented physical lines.
type chunkReader struct {
	reader io.Reader // reader supplies the source bytes.
	size   int       // size caps each read fragment.
}

// dataErrorReader returns bytes and an error from the same read.
type dataErrorReader struct {
	sent bool // sent tracks whether the combined data and error were returned.
}

// failingReader always returns an input error.
type failingReader struct{}

// Read returns at most size bytes from the wrapped reader.
func (r chunkReader) Read(data []byte) (int, error) {
	if len(data) > r.size {
		data = data[:r.size]
	}

	return r.reader.Read(data)
}

// Read returns a fixed error for parser error-propagation checks.
func (failingReader) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

// Read returns a partial source together with its terminal error once.
func (r *dataErrorReader) Read(data []byte) (int, error) {
	if r.sent {
		return 0, io.ErrUnexpectedEOF
	}

	r.sent = true

	return copy(data, "partial"), io.ErrUnexpectedEOF
}

// TestParseRulesLineSemantics verifies line endings, BOM, comments and literal escapes.
func TestParseRulesLineSemantics(t *testing.T) {
	t.Parallel()

	source := "\uFEFF# comment\r\n*.tmp\r\n!keep.tmp\r\n\\#literal\n\\!bang\n leading\nname\\ \t\n"

	rules, err := ParseRulesString(source, ParseOptions{})
	if err != nil {
		t.Fatalf("ParseRulesString: %v", err)
	}

	want := []Rule{
		{Action: ActionExclude, Pattern: "*.tmp"},
		{Action: ActionInclude, Pattern: "keep.tmp"},
		{Action: ActionExclude, Pattern: `\#literal`},
		{Action: ActionExclude, Pattern: `\!bang`},
		{Action: ActionExclude, Pattern: " leading"},
		{Action: ActionExclude, Pattern: "name\\ \t"},
	}
	if len(rules) != len(want) {
		t.Fatalf("rules=%+v, want %+v", rules, want)
	}

	for i := range want {
		if rules[i] != want[i] {
			t.Errorf("rules[%d]=%+v, want %+v", i, rules[i], want[i])
		}
	}
}

// TestParseRulesTrailingSpaceEscapeParity verifies escaped-space trimming parity.
func TestParseRulesTrailingSpaceEscapeParity(t *testing.T) {
	t.Parallel()

	tests := []struct {
		source string
		want   string
	}{
		{"plain   \n", "plain"},
		{"escaped\\ \n", `escaped\ `},
		{"even\\\\ \n", `even\\`},
		{"tab\t\n", "tab\t"},
	}
	for _, test := range tests {
		rules, err := ParseRulesString(test.source, ParseOptions{})
		if err != nil || len(rules) != 1 || rules[0].Pattern != test.want {
			t.Errorf("ParseRulesString(%q)=%+v, %v; want pattern %q", test.source, rules, err, test.want)
		}
	}

	blank, err := ParseRulesString("   \n", ParseOptions{})
	if err != nil || len(blank) != 0 {
		t.Fatalf("default all-space line: rules=%+v err=%v", blank, err)
	}

	kept, err := ParseRulesString("   \n", ParseOptions{KeepTrailingSpaces: true})
	if err != nil || len(kept) != 1 || kept[0].Pattern != "   " {
		t.Fatalf("KeepTrailingSpaces rules=%+v err=%v", kept, err)
	}
}

// TestParseRulesActionsAndPrefixes verifies action mapping and custom prefixes.
func TestParseRulesActionsAndPrefixes(t *testing.T) {
	t.Parallel()

	rules, err := ParseRulesString("*.c\n!*.tmp\n", ParseOptions{
		PlainAction:   ActionInclude,
		NegatedAction: ActionExclude,
	})
	if err != nil ||
		len(rules) != 2 ||
		rules[0].Action != ActionInclude ||
		rules[1].Action != ActionExclude {
		t.Fatalf("inverted actions: rules=%+v err=%v", rules, err)
	}

	custom, err := ParseRulesString(";;comment\n~keep\n", ParseOptions{
		CommentPrefix:  ";;",
		NegationPrefix: "~",
	})
	if err != nil ||
		len(custom) != 1 ||
		custom[0].Pattern != "keep" ||
		custom[0].Action != ActionInclude {
		t.Fatalf("custom prefixes: rules=%+v err=%v", custom, err)
	}

	disabled, err := ParseRulesString("!literal\n", ParseOptions{DisableNegation: true})
	if err != nil ||
		len(disabled) != 1 ||
		disabled[0].Pattern != "!literal" ||
		disabled[0].Action != ActionExclude {
		t.Fatalf("disabled negation: rules=%+v err=%v", disabled, err)
	}

	for _, source := range []string{"!", "!   \n"} {
		if _, err := ParseRulesString(source, ParseOptions{}); !errors.Is(err, ErrInvalidRule) ||
			!strings.Contains(err.Error(), "line 1") {
			t.Errorf("ParseRulesString(%q) error=%v, want line-numbered ErrInvalidRule", source, err)
		}
	}
}

// TestParseRulesRejectsInvalidOptionsAndSource verifies parser validation errors.
func TestParseRulesRejectsInvalidOptionsAndSource(t *testing.T) {
	t.Parallel()

	for _, options := range []ParseOptions{
		{CommentPrefix: "#", NegationPrefix: "#!"},
		{CommentPrefix: "\\#"},
		{CommentPrefix: "bad\n"},
		{PlainAction: Action(99)},
		{NegatedAction: Action(99)},
	} {
		if _, err := ParseRulesString("", options); !errors.Is(err, ErrInvalidParseOptions) {
			t.Errorf("ParseRulesString(empty, %+v) error=%v, want ErrInvalidParseOptions", options, err)
		}
	}

	for _, source := range []string{"#\xff\n", "a\x00b", "# comment\xff"} {
		if _, err := ParseRulesString(source, ParseOptions{}); !errors.Is(err, ErrInvalidRule) {
			t.Errorf("ParseRulesString(invalid source) error=%v, want ErrInvalidRule", err)
		}
	}
}

// TestParseRulesLimits verifies exact and over-limit parser boundaries.
func TestParseRulesLimits(t *testing.T) {
	t.Parallel()

	line, err := ParseRulesString(strings.Repeat("a", maxRuleLineBytes), ParseOptions{})
	if err != nil || len(line) != 1 {
		t.Fatalf("exact line limit: rules=%d err=%v", len(line), err)
	}

	if _, err := ParseRulesString(
		strings.Repeat("a", maxRuleLineBytes+1),
		ParseOptions{},
	); !errors.Is(
		err,
		ErrLimitExceeded,
	) {
		t.Fatalf("over line limit error=%v, want ErrLimitExceeded", err)
	}

	if _, err := ParseRulesString(strings.Repeat("a", maxRuleLineBytes)+"\r\n", ParseOptions{}); err != nil {
		t.Fatalf("exact CRLF line limit: %v", err)
	}

	if _, err := ParseRulesString(strings.Repeat("a", maxRuleLineBytes)+"\n", ParseOptions{}); err != nil {
		t.Fatalf("exact LF line limit: %v", err)
	}

	fragmented, err := ParseRules(chunkReader{
		reader: strings.NewReader("first\r\nsecond\nlast"),
		size:   2,
	}, ParseOptions{})
	if err != nil || !slices.Equal(fragmented, []Rule{
		{Action: ActionExclude, Pattern: "first"},
		{Action: ActionExclude, Pattern: "second"},
		{Action: ActionExclude, Pattern: "last"},
	}) {
		t.Fatalf("fragmented line endings: rules=%+v err=%v", fragmented, err)
	}

	rulesText := strings.Repeat("a\n", maxRules)
	rules, err := ParseRulesString(rulesText, ParseOptions{})

	if err != nil || len(rules) != maxRules {
		t.Fatalf("exact rule limit: rules=%d err=%v", len(rules), err)
	}

	if _, err := ParseRulesString(rulesText+"a", ParseOptions{}); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("over rule limit error=%v, want ErrLimitExceeded", err)
	}

	comments := strings.Repeat("#"+strings.Repeat("x", maxRuleLineBytes-1)+"\n", maxRulesSourceBytes/maxRuleLineBytes-1)
	remaining := maxRulesSourceBytes - len(comments)
	comments += "#" + strings.Repeat("x", remaining-1)

	if _, err := ParseRulesString(comments, ParseOptions{}); err != nil {
		t.Fatalf("exact source limit: %v", err)
	}

	if _, err := ParseRulesString(comments+"#", ParseOptions{}); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("over source limit error=%v, want ErrLimitExceeded", err)
	}
}

// TestParseRulesLinesParityAndStructuredOptions verifies line-list parity and source semantics.
func TestParseRulesLinesParityAndStructuredOptions(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name    string
		lines   []string
		options ParseOptions
	}{
		{
			name:  "defaults",
			lines: []string{"# heading", "", "*.tmp", "!keep.tmp"},
		},
		{
			name: "custom inverse options",
			lines: []string{
				"\uFEFF// heading", "", "plain", "!!!!double", `\#literal`, `\!literal`, " leading ", "tab\t ",
			},
			options: ParseOptions{
				CommentPrefix:  "//",
				NegationPrefix: "!!",
				PlainAction:    ActionInclude,
				NegatedAction:  ActionExclude,
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			got, err := ParseRulesLines(test.lines, test.options)
			if err != nil {
				t.Fatalf("ParseRulesLines: %v", err)
			}

			want, err := ParseRulesString(strings.Join(test.lines, "\n"), test.options)
			if err != nil {
				t.Fatalf("ParseRulesString parity: %v", err)
			}

			if !slices.Equal(got, want) {
				t.Fatalf("ParseRulesLines=%+v, want stream parity %+v", got, want)
			}
		})
	}

	kept, err := ParseRulesLines([]string{"name  "}, ParseOptions{KeepTrailingSpaces: true})
	if err != nil || len(kept) != 1 || kept[0].Pattern != "name  " {
		t.Fatalf("KeepTrailingSpaces lines=%+v err=%v", kept, err)
	}
}

// TestParseRulesLinesRejectsInvalidSources verifies element validation and atomic errors.
func TestParseRulesLinesRejectsInvalidSources(t *testing.T) {
	t.Parallel()

	if _, err := ParseRulesLines(
		nil, ParseOptions{PlainAction: Action(99)},
	); !errors.Is(err, ErrInvalidParseOptions) {
		t.Fatalf("invalid options on empty list error=%v, want ErrInvalidParseOptions", err)
	}

	for _, test := range []struct {
		lines []string
		line  string
	}{
		{[]string{"# comment\ncontinued"}, "line 1"},
		{[]string{"# comment\r\n"}, "line 1"},
		{[]string{"", "# comment\r"}, "line 2"},
		{[]string{"", "#\xff"}, "line 2"},
		{[]string{"", "#\x00"}, "line 2"},
		{[]string{"ok", "# skipped", "!"}, "line 3"},
	} {
		rules, err := ParseRulesLines(test.lines, ParseOptions{})
		if !errors.Is(err, ErrInvalidRule) ||
			len(rules) != 0 ||
			!strings.Contains(err.Error(), test.line) {
			t.Errorf(
				"ParseRulesLines(%q)=(%+v, %v), want atomic line-numbered ErrInvalidRule",
				test.lines, rules, err,
			)
		}
	}

	parsed, err := ParseRulesLines([]string{"foo["}, ParseOptions{})
	if err != nil || len(parsed) != 1 {
		t.Fatalf("malformed glob should remain line-valid: rules=%+v err=%v", parsed, err)
	}

	if _, err := NewMatcher(
		parsed,
		MatcherOptions{},
	); !errors.Is(err, ErrInvalidPattern) ||
		!strings.Contains(err.Error(), "rule 0") {
		t.Fatalf("compile malformed glob error=%v, want rule-indexed ErrInvalidPattern", err)
	}
}

// TestParseRulesLinesLimits verifies exact structured source, element and count limits.
func TestParseRulesLinesLimits(t *testing.T) {
	t.Parallel()

	exactLine := "#" + strings.Repeat("x", maxRuleLineBytes-1)
	if _, err := ParseRulesLines([]string{exactLine}, ParseOptions{}); err != nil {
		t.Fatalf("exact element limit: %v", err)
	}

	if _, err := ParseRulesLines(
		[]string{exactLine + "x"}, ParseOptions{},
	); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("over element limit error=%v, want ErrLimitExceeded", err)
	}

	lines := make([]string, 64)
	for i := range lines[:len(lines)-1] {
		lines[i] = exactLine
	}

	remaining := maxRulesSourceBytes - (len(lines)-1)*maxRuleLineBytes - (len(lines) - 1)
	lines[len(lines)-1] = "#" + strings.Repeat("x", remaining-1)

	if _, err := ParseRulesLines(lines, ParseOptions{}); err != nil {
		t.Fatalf("exact structured source limit: %v", err)
	}

	lines[len(lines)-1] += "x"
	if _, err := ParseRulesLines(
		lines, ParseOptions{},
	); !errors.Is(err, ErrLimitExceeded) {
		t.Fatalf("over structured source limit error=%v, want ErrLimitExceeded", err)
	}

	rules := make([]string, maxRules, maxRules+1)
	for i := range rules {
		rules[i] = "name"
	}

	if parsed, err := ParseRulesLines(
		rules, ParseOptions{},
	); err != nil || len(parsed) != maxRules {
		t.Fatalf("exact rule limit: rules=%d err=%v", len(parsed), err)
	}

	rules = append(rules, "last")
	if parsed, err := ParseRulesLines(
		rules, ParseOptions{},
	); !errors.Is(err, ErrLimitExceeded) || len(parsed) != 0 {
		t.Fatalf("over rule limit: rules=%d err=%v, want atomic ErrLimitExceeded", len(parsed), err)
	}
}

// TestParseRulesPropagatesReadError verifies underlying reader errors are wrapped.
func TestParseRulesPropagatesReadError(t *testing.T) {
	_, err := ParseRules(failingReader{}, ParseOptions{})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatalf("ParseRules error=%v, want wrapped read error", err)
	}

	partial, err := ParseRules(&dataErrorReader{}, ParseOptions{})
	if !errors.Is(err, io.ErrUnexpectedEOF) || partial != nil {
		t.Fatalf("ParseRules(data+error)=(%+v, %v), want no partial rules and wrapped read error", partial, err)
	}
}
