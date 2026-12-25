package partitions

import (
	"context"
	"fmt"
	"regexp"
	"time"

	"github.com/jackc/pgx/v5"
)

// Class is the retention class of a partition family (data-model/06 14.1): S short and fixed, M medium and fixed 90 days, L long (by plan). The class
// decides the drop rule, not the period: change_log is class S and monthly, outbox is class S and daily.
type Class string

const (
	ClassS Class = "S"
	ClassM Class = "M"
	ClassL Class = "L"
)

func (c Class) Valid() bool { return c == ClassS || c == ClassM || c == ClassL }

// Period is the width of one partition: PART-D daily, PART-M monthly.
type Period string

const (
	Daily   Period = "day"
	Monthly Period = "month"
)

// PreCreateDays is the horizon of a daily table (DEC-3). A monthly table is pre-created PreCreateMonths ahead (PART-M, 06 section 14.3).
const (
	PreCreateDays   = 30
	PreCreateMonths = 3
)

var identRe = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)

// Table is one managed partition family as read from partition_registry.
type Table struct {
	Parent string
	Class  Class
	Period Period
}

// Horizon is the last instant the table must be covered at now: now plus 30 days (daily) or three calendar months (monthly).
func (t Table) Horizon(now time.Time) time.Time {
	now = now.UTC()
	if t.Period == Monthly {
		return t.Start(now).AddDate(0, PreCreateMonths, 0)
	}
	return now.AddDate(0, 0, PreCreateDays)
}

// Start is the lower bound of the partition containing instant.
func (t Table) Start(instant time.Time) time.Time {
	u := instant.UTC()
	if t.Period == Monthly {
		return time.Date(u.Year(), u.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	return time.Date(u.Year(), u.Month(), u.Day(), 0, 0, 0, 0, time.UTC)
}

// Next is the upper bound of the partition that starts at start.
func (t Table) Next(start time.Time) time.Time {
	if t.Period == Monthly {
		return start.AddDate(0, 1, 0)
	}
	return start.AddDate(0, 0, 1)
}

// Name follows the bootstrap partitions: parent_YYYY_MM_DD (daily) and parent_YYYY_MM (monthly).
func (t Table) Name(start time.Time) string {
	if t.Period == Monthly {
		return t.Parent + start.Format("_2006_01")
	}
	return t.Parent + start.Format("_2006_01_02")
}

// registrySQL reads every table with an attached bounded partition: its classes (one value per table is required) and the bounds of its newest partition.
const registrySQL = `SELECT parent_table, array_agg(DISTINCT class ORDER BY class), (array_agg(range_from ORDER BY range_to DESC))[1], (array_agg(range_to ORDER BY range_to DESC))[1]
  FROM partition_registry WHERE state = 'attached' AND range_from > '-infinity' AND range_to < 'infinity' GROUP BY parent_table ORDER BY parent_table`

// Load reads the managed tables from the registry. A table with two classes, an unknown class, an unsafe name or a newest partition that is neither one UTC day
// nor one calendar month wide is an error for the whole load: the job refuses to guess.
func Load(ctx context.Context, q sender) ([]Table, error) {
	out, err := LoadBounded(ctx, q)
	if err != nil {
		return nil, err
	}
	boot, err := loadDefaultOnly(ctx, q)
	if err != nil {
		return nil, err
	}
	return append(out, boot...), nil
}

// LoadBounded is Load without the tables that have only their DEFAULT partition (rule H bootstrap).
func LoadBounded(ctx context.Context, q sender) ([]Table, error) {
	var out []Table
	err := eachRow(ctx, q, registrySQL, nil, func(rows pgx.Rows) error {
		var parent string
		var classes []string
		var from, to time.Time
		if err := rows.Scan(&parent, &classes, &from, &to); err != nil {
			return err
		}
		t, err := build(parent, classes, from.UTC(), to.UTC())
		out = append(out, t)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("partitions: read the registry: %w", err)
	}
	return out, nil
}

func build(parent string, classes []string, from, to time.Time) (Table, error) {
	if !identRe.MatchString(parent) {
		return Table{}, fmt.Errorf("partitions: unsafe table name %q in the registry", parent)
	}
	if len(classes) != 1 || !Class(classes[0]).Valid() {
		return Table{}, fmt.Errorf("partitions: %s must have exactly one class of S, M, L in the registry, has %v", parent, classes)
	}
	t := Table{Parent: parent, Class: Class(classes[0])}
	for _, p := range []Period{Daily, Monthly} {
		t.Period = p
		if t.Start(from).Equal(from) && t.Next(from).Equal(to) {
			return t, nil
		}
	}
	return Table{}, fmt.Errorf("partitions: %s: the newest registered partition %s to %s is neither one UTC day nor one calendar month", parent, from.Format(time.RFC3339), to.Format(time.RFC3339))
}
