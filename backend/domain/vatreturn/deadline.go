package vatreturn

import "time"

// FilingDeadline is when the return of a period ending on end has to be
// filed and paid: the last day of the month after the period (the Dutch
// rule, which the OSS return follows too).
func FilingDeadline(end time.Time) time.Time {
	firstOfNext := time.Date(end.Year(), end.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	return firstOfNext.AddDate(0, 1, -1)
}

// ToActOn is the period whose return the shop should look at on today:
// the oldest period that has ended without being filed, else the one
// running today; nil when there is neither.
func ToActOn(ps []Period, today time.Time) *Period {
	var due, running *Period
	for i := range ps {
		p := &ps[i]
		if p.Filed == nil && today.After(p.End) && (due == nil || p.Start.Before(due.Start)) {
			due = p
		}
		if !today.Before(p.Start) && !today.After(p.End) {
			running = p
		}
	}
	if due != nil {
		return due
	}
	return running
}
