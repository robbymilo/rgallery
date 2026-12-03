package timezone_test

import (
	"testing"
	"time"

	"github.com/robbymilo/rgallery/pkg/timezone"
	"github.com/stretchr/testify/require"
)

func TestDayRangeUsesBrowserTimezoneAndDST(t *testing.T) {
	loc := timezone.Location("America/Los_Angeles")
	start, end, err := timezone.DayRange("2025-03-09", loc)
	require.NoError(t, err)
	require.Equal(t, 23*time.Hour, end.Sub(start))
	require.Equal(t, "2025-03-09T08:00:00Z", start.Format(time.RFC3339))

	start, end, err = timezone.DayRange("2025-11-02", loc)
	require.NoError(t, err)
	require.Equal(t, 25*time.Hour, end.Sub(start))
	require.Equal(t, "2025-11-02T07:00:00Z", start.Format(time.RFC3339))
}

func TestInvalidTimezoneFallsBackToUTC(t *testing.T) {
	start, end, err := timezone.DayRange("2025-01-01", timezone.Location("not/a-zone"))
	require.NoError(t, err)
	require.Equal(t, "2025-01-01T00:00:00Z", start.Format(time.RFC3339))
	require.Equal(t, 24*time.Hour, end.Sub(start))
}

func TestDayRangeAtMidnightTransitions(t *testing.T) {
	for _, tt := range []struct {
		zone, day, start, end string
	}{
		{"America/Santiago", "2024-09-07", "2024-09-07T04:00:00Z", "2024-09-08T04:00:00Z"},
		{"America/Santiago", "2024-09-08", "2024-09-08T04:00:00Z", "2024-09-09T03:00:00Z"},
		{"America/Havana", "2024-11-03", "2024-11-03T04:00:00Z", "2024-11-04T05:00:00Z"},
		{"Pacific/Apia", "2011-12-30", "2011-12-30T10:00:00Z", "2011-12-30T10:00:00Z"},
		{"America/Los_Angeles", "2040-12-31", "2040-12-31T08:00:00Z", "2041-01-01T08:00:00Z"},
	} {
		t.Run(tt.zone+"/"+tt.day, func(t *testing.T) {
			start, end, err := timezone.DayRange(tt.day, timezone.Location(tt.zone))
			require.NoError(t, err)
			require.Equal(t, tt.start, start.Format(time.RFC3339))
			require.Equal(t, tt.end, end.Format(time.RFC3339))
		})
	}
}
