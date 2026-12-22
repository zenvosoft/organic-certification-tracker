package domain

import "time"

// Day is a calendar date such as 2026-03-31. Days compare like text. An empty
// day means "not set".
type Day string

// DayOf returns the local calendar date of t.
func DayOf(t time.Time) Day {
	if t.IsZero() {
		return ""
	}
	return Day(t.Local().Format("2006-01-02"))
}

// Today is the current date at the server.
func Today() Day { return DayOf(time.Now()) }

func (d Day) time() time.Time {
	t, _ := time.Parse("2006-01-02", string(d))
	return t
}

// Add returns the date n days later.
func (d Day) Add(n int) Day {
	if d == "" {
		return ""
	}
	return Day(d.time().AddDate(0, 0, n).Format("2006-01-02"))
}

// AddMonths returns the date n months later.
func (d Day) AddMonths(n int) Day {
	if d == "" {
		return ""
	}
	return Day(d.time().AddDate(0, n, 0).Format("2006-01-02"))
}

// DaysUntil counts the days from d to e.
func (d Day) DaysUntil(e Day) int { return int(e.time().Sub(d.time()).Hours() / 24) }

// String prints the date for people.
func (d Day) String() string {
	if d == "" {
		return ""
	}
	return d.time().Format("2 Jan 2006")
}
