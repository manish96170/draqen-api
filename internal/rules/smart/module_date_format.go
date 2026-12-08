package smart

import (
	"strings"
	"time"
)

// dateTok is a literal run or one layout token of the dashboard-style format (YYYY-MM-DD HH:mm).
type dateTok struct {
	lit    string
	layout string
}

// dateMap maps tokens to Go layout parts; longest tokens first. Text in [brackets] is literal.
var dateMap = []dateTok{
	{"YYYY", "2006"}, {"YY", "06"}, {"MMMM", "January"}, {"MMM", "Jan"}, {"MM", "01"}, {"M", "1"},
	{"dddd", "Monday"}, {"ddd", "Mon"}, {"DD", "02"}, {"D", "2"}, {"HH", "15"}, {"hh", "03"}, {"h", "3"},
	{"mm", "04"}, {"m", "4"}, {"ss", "05"}, {"s", "5"}, {"A", "PM"}, {"a", "pm"}, {"ZZ", "-0700"}, {"Z", "-07:00"},
}

// compileDate splits the format once at parse time. Only mapped tokens are layout; everything else is literal,
// so the argument can never inject Go layout syntax.
func compileDate(format string) []dateTok {
	var toks []dateTok
	lit := func(s string) {
		if n := len(toks); n > 0 && toks[n-1].layout == "" {
			toks[n-1].lit += s
		} else {
			toks = append(toks, dateTok{lit: s})
		}
	}
	for i := 0; i < len(format); {
		if format[i] == '[' {
			if j := strings.IndexByte(format[i:], ']'); j > 0 {
				lit(format[i+1 : i+j])
				i += j + 1
				continue
			}
		}
		matched := false
		for _, m := range dateMap {
			if strings.HasPrefix(format[i:], m.lit) {
				toks, i, matched = append(toks, m), i+len(m.lit), true
				break
			}
		}
		if !matched {
			lit(format[i : i+1])
			i++
		}
	}
	return toks
}

func formatDate(t time.Time, toks []dateTok) string {
	var sb strings.Builder
	for _, k := range toks {
		if k.layout == "" {
			sb.WriteString(k.lit)
		} else {
			sb.WriteString(t.Format(k.layout))
		}
	}
	return sb.String()
}
