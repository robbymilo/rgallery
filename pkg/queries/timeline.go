package queries

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	_ "modernc.org/sqlite"
	"zombiezen.com/go/sqlite"
	"zombiezen.com/go/sqlite/sqlitex"

	"github.com/robbymilo/rgallery/pkg/database"
	"github.com/robbymilo/rgallery/pkg/timezone"
	"github.com/robbymilo/rgallery/pkg/types"
)

type RawMinimalMedia = types.RawMinimalMedia
type GearItem = types.GearItem
type GearItems = types.GearItems
type Conf = types.Conf
type PrevNext = types.PrevNext

type TimelineResponse struct {
	Meta     Meta           `json:"meta"`
	Timeline []TimelineItem `json:"timeline"`
	Photos   []Photo        `json:"photos"`
}

type Meta struct {
	Total      int    `json:"total"`
	PageSize   int    `json:"pagesize"`
	NextCursor string `json:"nextCursor"`
}

type TimelineItem struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

type TimelineBucket struct {
	Date  string `json:"date"` // YYYY-MM
	Count int    `json:"count"`
}

type Photo struct {
	Id uint32 `json:"id"`
	W  int    `json:"w"`
	H  int    `json:"h"`
	C  string `json:"c"`
	T  string `json:"t,omitempty"`
	D  string `json:"d"` // YYYY-MM-DD
}

// GetTimeline returns media items in the new cursor-based format.
func GetTimeline(params *FilterParams, c Conf) (*TimelineResponse, error) {
	// Safety: Default PageSize
	if params.PageSize <= 0 {
		params.PageSize = 1000
	}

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

	response := &TimelineResponse{
		Timeline: []TimelineItem{},
		Photos:   []Photo{},
	}
	response.Meta.PageSize = params.PageSize
	loc := timezone.Location(params.Timezone)

	total, err := fetchTotalCount(conn, params, c)
	if err != nil {
		return nil, err
	}
	response.Meta.Total = total

	// calculate histogram for all items when cursor is 0
	if params.Cursor == 0 {
		timeline, err := fetchTimelineStats(conn, params, loc, c)
		if err != nil {
			return nil, err
		}
		if timeline != nil {
			response.Timeline = timeline
		}
	}

	photos, err := fetchPhotos(conn, params, loc, c)
	if err != nil {
		return nil, err
	}
	response.Photos = photos

	// 4. Next Cursor Logic
	if len(photos) >= params.PageSize {
		next := params.Cursor + params.PageSize
		if next < total {
			response.Meta.NextCursor = strconv.Itoa(next)
		}
	}

	return response, nil
}

// GetTimelineBuckets returns lightweight month metadata for virtual timeline positioning.
func GetTimelineBuckets(params *FilterParams, c Conf) ([]TimelineBucket, error) {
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

	days, err := fetchTimelineStats(conn, params, timezone.Location(params.Timezone), c)
	if err != nil {
		return nil, err
	}

	buckets := make([]TimelineBucket, 0)
	for _, day := range days {
		month := day.Date[:len(timezone.MonthLayout)]
		if last := len(buckets) - 1; last >= 0 && buckets[last].Date == month {
			buckets[last].Count += day.Count
		} else {
			buckets = append(buckets, TimelineBucket{Date: month, Count: day.Count})
		}
	}
	return buckets, nil
}

func fetchTotalCount(conn *sqlite.Conn, params *FilterParams, c Conf) (int, error) {
	baseQuery, args, err := buildBaseQuery(params, c)
	if err != nil {
		return 0, err
	}

	query := fmt.Sprintf("SELECT COUNT(*) %s", baseQuery)

	stmt, err := conn.Prepare(query)
	if err != nil {
		return 0, fmt.Errorf("prepare count: %w (query: %s)", err, query)
	}
	defer func() {
		if err := stmt.Finalize(); err != nil {
			c.Logger.Error("timeline: finalize stmt error", "err", err)
		}
	}()

	bindArgs(stmt, args)

	hasRow, err := stmt.Step()
	if err != nil {
		return 0, err
	}
	if hasRow {
		return int(stmt.ColumnInt64(0)), nil
	}
	return 0, nil
}

func fetchTimelineStats(conn *sqlite.Conn, params *FilterParams, loc *time.Location, c Conf) ([]TimelineItem, error) {
	baseQuery, args, err := buildBaseQuery(params, c)
	if err != nil {
		return nil, err
	}

	query := fmt.Sprintf(`SELECT m.date %s`, baseQuery)

	stmt, err := conn.Prepare(query)
	if err != nil {
		return nil, fmt.Errorf("prepare timeline: %w", err)
	}
	defer func() {
		if err := stmt.Finalize(); err != nil {
			c.Logger.Error("timeline: finalize stmt error: %v", "err", err)
		}
	}()

	bindArgs(stmt, args)

	counts := make(map[string]int)
	for {
		hasRow, err := stmt.Step()
		if err != nil {
			return nil, err
		}
		if !hasRow {
			break
		}
		day, err := timezone.DateInLocation(stmt.ColumnText(0), loc)
		if err != nil {
			return nil, fmt.Errorf("parse media date: %w", err)
		}
		counts[day]++
	}
	results := make([]TimelineItem, 0, len(counts))
	for day, count := range counts {
		results = append(results, TimelineItem{Date: day, Count: count})
	}
	slices.SortFunc(results, func(a, b TimelineItem) int { return strings.Compare(b.Date, a.Date) })
	return results, nil
}

func fetchPhotos(conn *sqlite.Conn, params *FilterParams, loc *time.Location, c Conf) ([]Photo, error) {
	baseQuery, args, err := buildBaseQuery(params, c)
	if err != nil {
		return nil, err
	}

	// Pagination represents media rows. Identical capture timestamps remain
	// independently retrievable and are counted consistently with Memories.
	query := fmt.Sprintf(`
		SELECT
			m.hash,
			m.width,
			m.height,
			m.color,
			m.date,
			m.mediatype

		%s
		ORDER BY m.%s %s, m.hash %s
		LIMIT %d OFFSET %d`,
		baseQuery,
		params.OrderBy, params.Direction, params.Direction,
		params.PageSize, params.Cursor,
	)

	stmt, err := conn.Prepare(query)
	if err != nil {
		return nil, fmt.Errorf("prepare photos: %w", err)
	}
	defer func() {
		if err := stmt.Finalize(); err != nil {
			c.Logger.Error("timeline: finalize stmt error: %v", "err", err)
		}
	}()

	bindArgs(stmt, args)

	results := make([]Photo, 0)
	for {
		hasRow, err := stmt.Step()
		if err != nil {
			return nil, err
		}
		if !hasRow {
			break
		}

		rawDate := stmt.ColumnText(4)
		shortDate := rawDate
		if day, err := timezone.DateInLocation(rawDate, loc); err == nil {
			shortDate = day
		}

		photo := Photo{
			Id: uint32(stmt.ColumnInt64(0)),
			W:  int(stmt.ColumnInt64(1)),
			H:  int(stmt.ColumnInt64(2)),
			C:  stmt.ColumnText(3),
			D:  shortDate,
		}

		t := stmt.ColumnText(5)
		if t == "video" {
			photo.T = "video"
		}

		results = append(results, photo)

	}
	return results, nil
}

func buildBaseQuery(params *FilterParams, c Conf) (string, []interface{}, error) {
	var sb strings.Builder
	var args []interface{}
	var where []string

	term, _ := sanitizeSearchInput(params.Term)
	if term != "" {
		// join virtual table to main table
		sb.WriteString(" FROM media m ")
		sb.WriteString(" INNER JOIN images_virtual v ON m.hash = v.hash ")
		where = append(where, "images_virtual MATCH ?")
		args = append(args, term)
	} else {
		sb.WriteString(" FROM media m ")
	}

	if params.Subject != "" {
		where = append(where, `m.hash IN (
			SELECT it.image_id
			FROM images_tags it
			JOIN tags t ON it.tag_id = t.id
			WHERE t.key = ?
		)`)
		args = append(args, params.Subject)
	}

	// Filters
	where = append(where, "m.rating >= ?")
	args = append(args, params.Rating)

	if params.From != "" {
		where = append(where, "m.date >= ?")
		args = append(args, params.From)
	}

	if params.To != "" {
		where = append(where, "m.date <= ?")
		args = append(args, params.To)
	}

	if params.Camera != "" {
		where = append(where, "m.camera = ?")
		args = append(args, params.Camera)
	}

	if params.Lens != "" {
		lensVariants := []string{params.Lens}
		for k, v := range c.Aliases.Lenses {
			if k == params.Lens {
				for ak, av := range c.Aliases.Lenses {
					if v == av {
						lensVariants = append(lensVariants, ak)
					}
				}
				lensVariants = append(lensVariants, v)
			} else if v == params.Lens {
				lensVariants = append(lensVariants, k)
			}
		}

		placeholders := make([]string, len(lensVariants))
		for i, v := range lensVariants {
			placeholders[i] = "?"
			args = append(args, v)
		}
		where = append(where, fmt.Sprintf("m.lens IN (%s)", strings.Join(placeholders, ",")))
	}

	if params.Folder != "" {
		where = append(where, "m.folder = ?")
		args = append(args, params.Folder)
	}

	if params.MediaType != "" {
		where = append(where, "m.mediatype = ?")
		args = append(args, params.MediaType)
	}

	if params.Software != "" {
		where = append(where, "m.software = ?")
		args = append(args, params.Software)
	}

	if params.FocalLength35 != 0 {
		where = append(where, "m.focallength35 = ?")
		args = append(args, params.FocalLength35)
	}

	if len(where) > 0 {
		sb.WriteString(" WHERE ")
		sb.WriteString(strings.Join(where, " AND "))
	}

	return sb.String(), args, nil
}

func bindArgs(stmt *sqlite.Stmt, args []interface{}) {
	for i, arg := range args {
		idx := i + 1
		switch v := arg.(type) {
		case int:
			stmt.BindInt64(idx, int64(v))
		case int64:
			stmt.BindInt64(idx, v)
		case float64:
			stmt.BindFloat(idx, v)
		case string:
			stmt.BindText(idx, v)
		case bool:
			stmt.BindBool(idx, v)
		default:
			stmt.BindText(idx, fmt.Sprintf("%v", v))
		}
	}
}

func sanitizeSearchInput(input string) (string, error) {
	// Bind literal phrases, not FTS operators. Preserve punctuation so FTS
	// tokenizes words the same way as the indexed text.
	input = strings.TrimSpace(input)
	if input == "" {
		return "", nil
	}
	var terms []string
	for _, term := range strings.Fields(input) {
		// The trigram index cannot match words shorter than three characters.
		if len([]rune(term)) >= 3 {
			terms = append(terms, `"`+strings.ReplaceAll(term, `"`, `""`)+`"`)
		}
	}
	if len(terms) == 0 {
		return `"` + strings.ReplaceAll(input, `"`, `""`) + `"`, nil
	}
	return strings.Join(terms, " AND "), nil
}
