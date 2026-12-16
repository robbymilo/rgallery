package queries

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/robbymilo/rgallery/pkg/database"
	"github.com/robbymilo/rgallery/pkg/sizes"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"
)

// GetNext returns the nearest following items in timeline order.
func GetNext(hash uint32, total int, params FilterParams, c Conf) ([]PrevNext, error) {
	return neighbors(hash, total, false, params, c)
}

// GetPrevious returns up to three preceding items in timeline order.
func GetPrevious(hash uint32, params FilterParams, c Conf) ([]PrevNext, error) {
	return neighbors(hash, 3, true, params, c)
}

func neighbors(hash uint32, limit int, previous bool, params FilterParams, c Conf) ([]PrevNext, error) {
	pool, err := sqlitex.NewPool(database.NewSqlConnectionString(c), sqlitex.PoolOptions{
		Flags:    sqlite.OpenReadOnly,
		PoolSize: 1,
	})
	if err != nil {
		return nil, fmt.Errorf("error opening sqlite db pool: %v", err)
	}
	defer func() {
		if err := pool.Close(); err != nil {
			c.Logger.Error("error closing pool", "err", err)
		}
	}()

	conn, err := pool.Take(context.Background())
	if err != nil {
		return nil, fmt.Errorf("failed to take connection from pool: %w", err)
	}
	defer pool.Put(conn)

	base, args, err := buildBaseQuery(&params, c)
	if err != nil {
		return nil, err
	}

	// Seek from the stored sort key so ties use the same ID order as the timeline.
	column := "date"
	if params.OrderBy == "modified" {
		column = "modified"
	}
	op, direction := "<", "DESC"
	if (params.Direction == "asc") != previous {
		op, direction = ">", "ASC"
	}
	query := fmt.Sprintf(`SELECT m.hash, m.color, m.mediatype, m.path, m.width, m.height, m.date
		%s AND (m.%s, m.hash) %s (SELECT %s, hash FROM media WHERE hash = ?)
		ORDER BY m.%s %s, m.hash %s LIMIT ?`, base, column, op, column, column, direction, direction)
	stmt, err := conn.Prepare(query)
	if err != nil {
		return nil, fmt.Errorf("prepare media neighbors: %w", err)
	}
	defer func() {
		if err := stmt.Finalize(); err != nil {
			c.Logger.Error("media neighbors: finalize stmt error", "err", err)
		}
	}()
	bindArgs(stmt, append(args, int64(hash), limit))
	items := make([]PrevNext, 0)
	for {
		hasRow, err := stmt.Step()
		if err != nil {
			return nil, fmt.Errorf("error stepping through result set: %v", err)
		}
		if !hasRow {
			break
		}

		media := PrevNext{
			Hash:      uint32(stmt.ColumnInt64(0)),
			Color:     stmt.ColumnText(1),
			Mediatype: stmt.ColumnText(2),
			Path:      stmt.ColumnText(3),
			Width:     int(stmt.ColumnInt64(4)),
			Height:    int(stmt.ColumnInt64(5)),
		}

		t, err := time.Parse(database.MediaDateLayout, stmt.ColumnText(6))
		if err != nil {
			return nil, fmt.Errorf("error parsing date for media item: %v", err)
		}

		media.Date = t
		media.Srcset = sizes.Srcset(media.Hash, media.Width, media.Path, c)

		items = append(items, media)
	}

	if previous {
		slices.Reverse(items)
	}
	return items, nil
}
