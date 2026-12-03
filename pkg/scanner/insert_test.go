package scanner

import (
	"database/sql"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/robbymilo/rgallery/pkg/database"
	"github.com/stretchr/testify/require"
)

func TestInsertMediaItemStoresCaptureInstantInUTC(t *testing.T) {
	c := Conf{Data: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	database.CreateDB(c)
	captured, err := time.Parse(time.RFC3339Nano, "2025-01-01T23:30:00.123-05:00")
	require.NoError(t, err)
	require.NoError(t, insertMediaItem(Media{
		Hash:     1,
		Path:     "sample/photo.jpg",
		Folder:   "sample",
		Date:     captured,
		Modified: captured,
	}, c, nil))

	db, err := sql.Open("sqlite", database.NewSqlConnectionString(c))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})
	var stored string
	require.NoError(t, db.QueryRow("SELECT date FROM media WHERE hash = 1").Scan(&stored))
	require.Equal(t, "2025-01-02T04:30:00.123Z", stored)
}
