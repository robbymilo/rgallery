package queries_test

import (
	"database/sql"
	"testing"

	"github.com/robbymilo/rgallery/pkg/database"
	"github.com/robbymilo/rgallery/pkg/queries"
	"github.com/stretchr/testify/require"
)

func TestMemoriesIncludesStartAndExcludesEnd(t *testing.T) {
	c := mediaFixture(t)
	db, err := sql.Open("sqlite", database.NewSqlConnectionString(c))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})
	_, err = db.Exec(`UPDATE media SET subject = '[]', date = CASE hash
		WHEN 1 THEN '2025-01-01T08:00:00.000Z'
		WHEN 2 THEN '2025-01-02T07:59:59.999Z'
		WHEN 3 THEN '2025-01-02T08:00:00.000Z' END`)
	require.NoError(t, err)

	memories, err := queries.GetMemories("2026-01-01", "America/Los_Angeles", c)
	require.NoError(t, err)
	require.Len(t, memories, 1)
	require.Equal(t, "2025-01-01", memories[0].Value)
	require.Equal(t, 2, memories[0].Total)
	require.ElementsMatch(t, []uint32{1, 2}, []uint32{memories[0].Media[0].Hash, memories[0].Media[1].Hash})
}
