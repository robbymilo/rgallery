package server_test

import (
	"database/sql"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/robbymilo/rgallery/pkg/database"
	"github.com/robbymilo/rgallery/pkg/middleware"
	"github.com/robbymilo/rgallery/pkg/queries"
	"github.com/robbymilo/rgallery/pkg/server"
	"github.com/robbymilo/rgallery/pkg/types"
	"github.com/stretchr/testify/require"
)

func TestTimelineBucketUsesLocalMonthBoundaries(t *testing.T) {
	c := types.Conf{Data: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	database.CreateDB(c)
	db, err := sql.Open("sqlite", database.NewSqlConnectionString(c))
	require.NoError(t, err)
	t.Cleanup(func() {
		require.NoError(t, db.Close())
	})
	_, err = db.Exec(`INSERT INTO media(hash, date, rating) VALUES
		(1, '2025-01-01T07:59:59.999Z', 0),
		(2, '2025-01-01T08:00:00.000Z', 0),
		(3, '2025-02-01T07:59:59.999Z', 0),
		(4, '2025-02-01T08:00:00.000Z', 0)`)
	require.NoError(t, err)

	handler := middleware.Params(c)(middleware.Config(c)(http.HandlerFunc(server.ServeTimelineBucket)))
	request := httptest.NewRequest(http.MethodGet, "/api/timeline/bucket?month=2025-01&timezone=America/Los_Angeles", nil)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var page queries.TimelineResponse
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &page))
	require.Equal(t, 2, page.Meta.Total)
	require.Len(t, page.Photos, 2)
	require.Equal(t, "2025-01-31", page.Photos[0].D)
	require.Equal(t, "2025-01-01", page.Photos[1].D)
}
