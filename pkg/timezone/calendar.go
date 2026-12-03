package timezone

import (
	"fmt"
	"time"
)

const DateLayout = "2006-01-02"
const MonthLayout = "2006-01"

// Location returns an IANA location, falling back to UTC for an empty or
// invalid browser-supplied timezone. API callers should not trust TZ from the
// server process for calendar calculations.
func Location(name string) *time.Location {
	if name == "" || name == "Local" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

func ParseDate(value string) (time.Time, error) {
	parsed, err := time.Parse(DateLayout, value)
	if err != nil {
		return time.Time{}, fmt.Errorf("invalid calendar date %q: %w", value, err)
	}
	return parsed, nil
}

// DayRange returns the UTC instants covering one calendar day in loc. The end
// is exclusive, so this remains correct on 23- and 25-hour DST days.
func DayRange(value string, loc *time.Location) (time.Time, time.Time, error) {
	date, err := ParseDate(value)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return startOfDay(date, loc), startOfDay(date.AddDate(0, 0, 1), loc), nil
}

// MonthRange returns the UTC bounds of a local calendar month with an exclusive end.
func MonthRange(value string, loc *time.Location) (time.Time, time.Time, error) {
	month, err := time.Parse(MonthLayout, value)
	if err != nil {
		return time.Time{}, time.Time{}, err
	}
	return startOfDay(month, loc), startOfDay(month.AddDate(0, 1, 0), loc), nil
}

func startOfDay(date time.Time, loc *time.Location) time.Time {
	// All IANA offsets are less than 24 hours. Walk forward through the
	// applicable offsets to find the first instant at or after local midnight.
	for probe := date.Add(-24 * time.Hour); ; {
		local := probe.In(loc)
		_, offset := local.Zone()
		_, zoneEnd := local.ZoneBounds()
		midnight := date.Add(-time.Duration(offset) * time.Second)
		if midnight.Before(probe) {
			return probe
		}
		if !zoneEnd.IsZero() && !zoneEnd.After(probe) {
			// Go's extrapolated zone bounds can end a day early in a leap year.
			zoneEnd = time.Date(probe.Year()+1, time.January, 1, 0, 0, 0, 0, time.UTC)
		}
		if zoneEnd.IsZero() || midnight.Before(zoneEnd) {
			return midnight
		}
		probe = zoneEnd.UTC()
	}
}

func DateInLocation(value string, loc *time.Location) (string, error) {
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return "", err
	}
	return parsed.In(loc).Format(DateLayout), nil
}
