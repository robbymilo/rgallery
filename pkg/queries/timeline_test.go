package queries_test

import (
	"database/sql"
	"io"
	"log/slog"
	"testing"

	"github.com/robbymilo/rgallery/pkg/database"
	"github.com/robbymilo/rgallery/pkg/queries"
	"github.com/robbymilo/rgallery/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func mediaFixture(t *testing.T) types.Conf {
	t.Helper()
	c := types.Conf{Data: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	database.CreateDB(c)
	db, err := sql.Open("sqlite", database.NewSqlConnectionString(c))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})
	for _, id := range []int{1, 2, 3} {
		_, err = db.Exec(`INSERT INTO media (hash, path, date, modified, folder, rating, width, height, latitude, longitude) VALUES (?, '20250101-senično/NOT-NIKON.jpg', '2025-01-01T00:00:00.000Z', '2025-01-01T00:00:00.000Z', '20250101-senično', 5, 100, 100, 46, 14)`, id)
		require.NoError(t, err)
	}
	return c
}

func TestTimelineKeepsMediaRowsWithTimestampCollisionsAcrossPages(t *testing.T) {
	c := mediaFixture(t)
	for _, direction := range []string{"asc", "desc"} {
		t.Run(direction, func(t *testing.T) {
			result, err := queries.GetTimeline(&types.FilterParams{OrderBy: "date", Direction: direction, PageSize: 1}, c)
			require.NoError(t, err)
			assert.Equal(t, 3, result.Meta.Total)
			require.Len(t, result.Photos, 1)
			require.Len(t, result.Timeline, 1)
			assert.Equal(t, 3, result.Timeline[0].Count)

			next, err := queries.GetTimeline(&types.FilterParams{OrderBy: "date", Direction: direction, PageSize: 1, Cursor: 1}, c)
			require.NoError(t, err)
			assert.Equal(t, 3, next.Meta.Total)
			require.Len(t, next.Photos, 1)
			assert.Empty(t, next.Timeline)
		})
	}
}

func TestTimelineBucketsGroupByMonth(t *testing.T) {
	c := mediaFixture(t)
	db, err := sql.Open("sqlite", database.NewSqlConnectionString(c))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})
	_, err = db.Exec("UPDATE media SET date = '2025-01-01T08:00:00.000Z' WHERE hash = 3")
	require.NoError(t, err)

	result, err := queries.GetTimelineBuckets(&types.FilterParams{Timezone: "America/Los_Angeles"}, c)
	require.NoError(t, err)
	assert.Equal(t, []queries.TimelineBucket{{Date: "2025-01", Count: 1}, {Date: "2024-12", Count: 2}}, result)
}

func TestSearchTreatsOperatorsAndPunctuationLiterally(t *testing.T) {
	c := mediaFixture(t)
	for _, term := range []string{"NOT", "NIKON OR", "20250101-senično", `"NIKON"`, "(NIKON)"} {
		t.Run(term, func(t *testing.T) {
			result, err := queries.GetTimeline(&types.FilterParams{Term: term, OrderBy: "date", Direction: "desc"}, c)
			require.NoError(t, err)
			if term == "NOT" || term == "20250101-senično" {
				assert.Equal(t, 3, result.Meta.Total)
			}
		})
	}
}

func TestTimelineCountsEachMediaOnceForSubjectFilter(t *testing.T) {
	c := mediaFixture(t)
	db, err := sql.Open("sqlite", database.NewSqlConnectionString(c))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})
	_, err = db.Exec("INSERT INTO tags(id, key, value) VALUES (10, 'idaho', 'Idaho')")
	require.NoError(t, err)
	_, err = db.Exec("INSERT INTO images_tags(image_id, tag_id) VALUES (1, 10), (1, 10), (2, 10)")
	require.NoError(t, err)

	result, err := queries.GetTimeline(&types.FilterParams{OrderBy: "date", Direction: "asc", Subject: "idaho"}, c)
	require.NoError(t, err)
	require.Equal(t, 2, result.Meta.Total)
	require.Equal(t, []queries.TimelineItem{{Date: "2025-01-01", Count: 2}}, result.Timeline)
	require.Len(t, result.Photos, 2)
	assert.Equal(t, uint32(1), result.Photos[0].Id)
	assert.Equal(t, uint32(2), result.Photos[1].Id)
}

func TestNeighborsFollowTimelineWithTimestampCollisions(t *testing.T) {
	c := mediaFixture(t)
	for _, direction := range []string{"asc", "desc"} {
		t.Run(direction, func(t *testing.T) {
			params := types.FilterParams{OrderBy: "date", Direction: direction, PageSize: 3}
			result, err := queries.GetTimeline(&params, c)
			require.NoError(t, err)
			require.Len(t, result.Photos, 3)
			for i, photo := range result.Photos {
				previous, err := queries.GetPrevious(photo.Id, params, c)
				require.NoError(t, err)
				next, err := queries.GetNext(photo.Id, 6, params, c)
				require.NoError(t, err)
				require.Len(t, previous, i)
				require.Len(t, next, 2-i)
				for j, item := range previous {
					assert.Equal(t, result.Photos[j].Id, item.Hash)
				}
				for j, item := range next {
					assert.Equal(t, result.Photos[i+1+j].Id, item.Hash)
				}
			}
		})
	}
}
