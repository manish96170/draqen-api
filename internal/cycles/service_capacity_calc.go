package cycles

import (
	"math"
	"time"
)

func round2(x float64) float64 { return math.Round(x*100) / 100 }

func round1(x float64) float64 { return math.Round(x*10) / 10 }

// maxSpanDays bounds the working-day count; a cycle longer than ten years counts its first ten.
const maxSpanDays = 3660

// workingDaysIn counts the local days of [starts, ends) whose weekday (0 is Sunday) is in days.
func workingDaysIn(loc *time.Location, starts, ends time.Time, days []int) int {
	set := map[int]bool{}
	for _, d := range days {
		set[d] = true
	}
	n := 0
	for d, i := LocalMidnight(loc, starts), 0; d.Before(ends) && i < maxSpanDays; d, i = AddLocalDays(loc, d, 1), i+1 {
		if set[int(d.In(loc).Weekday())] {
			n++
		}
	}
	return n
}

// effectiveCapacity is RULE-17: capacity * availability / 100 - time_off * (capacity / working days), floored at 0; the unit issues ignores time off.
func effectiveCapacity(unit CapacityUnit, capacity float64, availability int, timeOff float64, workingDays int) float64 {
	eff := capacity * float64(availability) / 100
	if unit != UnitIssues && workingDays > 0 {
		eff -= timeOff * (capacity / float64(workingDays))
	}
	return round2(math.Max(eff, 0))
}

// statusOf applies RULE-17 to one member: over_capacity is planned above a positive effective capacity.
func statusOf(c Cycle, m MemberLoad, workingDays int) CapacityStatus {
	eff := effectiveCapacity(c.CapacityUnit, m.Capacity, m.Availability, m.TimeOffDays, workingDays)
	planned := round2(m.Planned)
	return CapacityStatus{UserID: m.UserID, Capacity: m.Capacity, Effective: eff, Planned: planned, Complete: round2(m.Completed),
		Availability: m.Availability, TimeOffDays: m.TimeOffDays, Over: eff > 0 && planned > eff, AutoCopied: m.AutoCopied, Unit: c.CapacityUnit}
}

func listOf(c Cycle, rep CapacityReport, workingDays int) CapacityList {
	out := CapacityList{Rows: make([]CapacityStatus, 0, len(rep.Members)), CapacityTotal: round2(rep.CapacityTotal),
		PlannedTotal: round2(rep.PlannedTotal), UnassignedPlanned: round2(rep.UnassignedPlanned)}
	for _, m := range rep.Members {
		out.Rows = append(out.Rows, statusOf(c, m, workingDays))
	}
	return out
}
