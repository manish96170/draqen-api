package filter

import "time"

// dateCmp compares a date or datetime column against a date value (F07 4.4). A date column holds `YYYY-MM-DD` (a time.Time is read as
// its date in the workspace zone) and compares as that string. A datetime column holds a time.Time or an RFC 3339 string.
func (r *run) dateCmp(fd Field, op string, operand, val any) (Tri, error) {
	if val == nil {
		return nullResult(op), nil
	}
	ops, err := operands(op, operand)
	if err != nil {
		return TriUnknown, err
	}
	if err := r.charge(len(ops)); err != nil {
		return TriUnknown, err
	}
	hit := false
	for _, o := range ops {
		s, ok := o.(string)
		if !ok {
			return TriUnknown, bad("a date, datetime or duration is expected")
		}
		dv, err := r.date(s)
		if err != nil {
			return TriUnknown, err
		}
		var h bool
		if fd.Type == TDate {
			h, err = r.dayHit(op, val, dv)
		} else {
			h, err = r.instantHit(op, val, dv)
		}
		if err != nil {
			return TriUnknown, err
		}
		hit = hit || h
	}
	return triOf(hit == positive(op)), nil
}

func (r *run) date(s string) (DateValue, error) {
	if dv, ok := r.dates[s]; ok {
		return dv, nil
	}
	dv, err := ResolveDate(s, r.ec.Rel)
	if err != nil {
		return DateValue{}, err
	}
	r.dates[s] = dv
	return dv, nil
}

func (r *run) instant(val any) (time.Time, error) {
	switch t := val.(type) {
	case time.Time:
		return t, nil
	case string:
		return time.Parse(time.RFC3339Nano, t)
	}
	return time.Time{}, badSnap("datetime")
}

func (r *run) dayHit(op string, val any, dv DateValue) (bool, error) {
	var day string
	switch t := val.(type) {
	case string:
		day = t
		if len(day) > 10 {
			in, err := r.instant(t)
			if err != nil {
				return false, badSnap("date")
			}
			day = in.In(r.ec.Rel.loc()).Format(time.DateOnly)
		}
	case time.Time:
		day = t.In(r.ec.Rel.loc()).Format(time.DateOnly)
	default:
		return false, badSnap("date")
	}
	return cmpOrdered(op, day, dv.Date), nil
}

// instantHit: eq on a whole-day operand (date only or relative) is the TZ day [DayStart, DayEnd); every other case, and lt, lte, gt
// and gte always, compares the instant itself (F07 4.4).
func (r *run) instantHit(op string, val any, dv DateValue) (bool, error) {
	t, err := r.instant(val)
	if err != nil {
		return false, badSnap("datetime")
	}
	if dv.Day && (op == "eq" || op == "neq" || op == "in" || op == "nin") {
		return !t.Before(dv.DayStart) && t.Before(dv.DayEnd), nil
	}
	c := t.Compare(dv.Instant)
	return cmpOrdered(op, c, 0), nil
}

func cmpOrdered[T int | string](op string, a, b T) bool {
	switch op {
	case "lt":
		return a < b
	case "lte":
		return a <= b
	case "gt":
		return a > b
	case "gte":
		return a >= b
	}
	return a == b
}
