package glossary

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

// Clock is the time source of the regex budget; clock.Clock satisfies it.
type Clock interface{ Now() time.Time }

// CompileRegex compiles an entry pattern with RE2 (Go regexp, linear time, no
// look-around or back-references) and leftmost-longest semantics. Patterns
// over MaxRegexRunes runes are refused.
func CompileRegex(pattern string) (*regexp.Regexp, error) {
	if pattern == "" || utf8.RuneCountInString(pattern) > MaxRegexRunes {
		return nil, fmt.Errorf("%w: empty or longer than %d characters", ErrRegexInvalid, MaxRegexRunes)
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrRegexInvalid, err)
	}
	re.Longest()
	return re, nil
}

// ValidateRegex is the save-time check of RULE-10: the pattern compiles, does
// not match the empty string, finds no zero-width match in a 10 KB sample and
// finishes the sample within BudgetDuration of clk. A nil clk skips only the
// wall-clock check; the other checks are deterministic.
func ValidateRegex(pattern string, clk Clock) error {
	re, err := CompileRegex(pattern)
	if err != nil {
		return err
	}
	if re.MatchString("") {
		return fmt.Errorf("%w: matches the empty string", ErrRegexInvalid)
	}
	sample := budgetSample()
	var start time.Time
	if clk != nil {
		start = clk.Now()
	}
	spans := re.FindAllStringIndex(sample, -1)
	if clk != nil && clk.Now().Sub(start) > BudgetDuration {
		return fmt.Errorf("%w: over the %s budget on a %d byte sample", ErrRegexInvalid, BudgetDuration, budgetTextSize)
	}
	for _, sp := range spans {
		if sp[0] == sp[1] {
			return fmt.Errorf("%w: matches the empty string", ErrRegexInvalid)
		}
	}
	return nil
}

// budgetSample is a fixed 10 KB text: Latin words, digits, punctuation, CJK and
// a long single-character run.
func budgetSample() string {
	const unit = "The quick brown fox, 123 jumps over the lazy dog. \u65e5\u672c\u8a9e\u306e\u30c6\u30b9\u30c8 caf\u00e9 \n"
	var b strings.Builder
	for b.Len() < budgetTextSize/2 {
		b.WriteString(unit)
	}
	b.WriteString(strings.Repeat("a", budgetTextSize/2))
	return b.String()
}
