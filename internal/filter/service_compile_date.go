package filter

import "time"

var relSQL = map[string]string{"lt": "<", "lte": "<=", "gt": ">", "gte": ">="}

// dateCmp compiles a date column (compares the TZ calendar day) or a datetime column (lt, lte, gt, gte compare the instant; eq and
// neq on a whole-day operand compare the TZ day range [DayStart, DayEnd), F07 4.4). All bound values are typed parameters.
func (m *emitter) dateCmp(fd Field, ref colRef, op string, operand any) (string, error) {
	ops, err := operands(op, operand)
	if err != nil {
		return "", err
	}
	dvs := make([]DateValue, len(ops))
	for i, o := range ops {
		s, ok := o.(string)
		if !ok {
			return "", bad("a date, datetime or duration is expected")
		}
		if dvs[i], err = ResolveDate(s, m.cc.Rel); err != nil {
			return "", err
		}
	}
	var pos string
	switch {
	case relSQL[op] != "" && fd.Type == TDate:
		pos = ref.expr + " " + relSQL[op] + " " + m.b.Arg(dvs[0].Date) + "::date"
	case relSQL[op] != "":
		pos = ref.expr + " " + relSQL[op] + " " + m.b.Arg(dvs[0].Instant) + "::timestamptz"
	case fd.Type == TDate:
		days := make([]string, len(dvs))
		for i, d := range dvs {
			days[i] = d.Date
		}
		pos = ref.expr + " = ANY(" + m.b.Arg(days) + "::date[])"
	default:
		pos = m.instantEq(ref.expr, dvs)
	}
	if positive(op) {
		return pos, nil
	}
	return negate(ref, pos), nil
}

// instantEq is "equals one of" on a timestamptz column: a whole-day operand is a half open range, any other the exact instant.
func (m *emitter) instantEq(col string, dvs []DateValue) string {
	var exact []time.Time
	var parts []string
	for _, d := range dvs {
		if d.Day {
			parts = append(parts, "("+col+" >= "+m.b.Arg(d.DayStart)+"::timestamptz AND "+col+" < "+m.b.Arg(d.DayEnd)+"::timestamptz)")
		} else {
			exact = append(exact, d.Instant)
		}
	}
	if len(exact) > 0 {
		parts = append(parts, col+" = ANY("+m.b.Arg(exact)+"::timestamptz[])")
	}
	return joinSQL(parts, " OR ", "FALSE")
}
