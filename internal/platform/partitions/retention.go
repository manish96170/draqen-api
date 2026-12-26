package partitions

import "time"

// AlertWindow is the time between the first notice that a partition (or any partition of the environment) is droppable and the first drop.
const AlertWindow = 7 * 24 * time.Hour

// ErrNoRetention: the partition has no declared retention, so it is never dropped: class L is by plan or product rule, and a class S table that is not in the
// table of fixed days below has none either (fail closed).
var ErrNoRetention = &Coded{Code: "partition_retention_unknown"}

// sDays are the fixed retention days of the class S tables (data-model/06 14.3, DEC-3). Class M is 90 days for every table.
var sDays = map[string]int{"outbox": 7, "consumer_inbox": 2, "change_log": 30, "sync_log": 30}

const mDays = 90

// RetentionDays is the declared retention of a table of the class, or ErrNoRetention.
func RetentionDays(parent string, class Class) (int, error) {
	switch class {
	case ClassM:
		return mDays, nil
	case ClassS:
		if d, ok := sDays[parent]; ok {
			return d, nil
		}
	}
	return 0, &Coded{Code: ErrNoRetention.Code, Msg: parent + " has class " + string(class) + " and no declared retention"}
}

// Droppable is true when the whole range of the partition is older than the retention: range_to <= now - retention, never earlier.
func Droppable(rangeTo, now time.Time, days int) bool {
	return !rangeTo.After(now.UTC().AddDate(0, 0, -days))
}
