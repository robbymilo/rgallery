package server

import (
	"net/http"
	"strconv"
	"time"

	cache "github.com/patrickmn/go-cache"
	"github.com/robbymilo/rgallery/pkg/database"
	"github.com/robbymilo/rgallery/pkg/queries"
	"github.com/robbymilo/rgallery/pkg/render"
	"github.com/robbymilo/rgallery/pkg/timezone"
	"github.com/robbymilo/rgallery/pkg/types"
)

type Media = types.Media
type Memories = types.Memories
type Filter = types.Filter
type CacheKey = types.CacheKey

func ServeTimeline(w http.ResponseWriter, r *http.Request) {
	c := r.Context().Value(ConfigKey{}).(Conf)

	params := r.Context().Value(ParamsKey{}).(FilterParams)
	var response *queries.TimelineResponse
	w.Header().Set("Access-Control-Allow-Origin", "*")

	cacheContext := r.Context().Value(CacheKey{}).(map[string]interface{})
	cacheHandle := cacheContext["cache"].(*cache.Cache)
	cacheMap, ok := cacheContext["response"].(*queries.TimelineResponse)
	if ok {
		err := render.RenderJson(w, r, cacheMap)
		if err != nil {
			c.Logger.Error("error rendering cached timeline response", "error", err)
		}
		return
	}

	cursorQuery := r.URL.Query().Get("cursor")
	if cursorQuery != "" {
		var err error
		params.Cursor, err = strconv.Atoi(cursorQuery)
		if err != nil {
			params.Cursor = 0
		}
	} else {
		params.Cursor = 0
	}

	params.PageSize = 1000
	if params.Timezone == "" {
		params.Timezone = "UTC"
	}

	response, err := queries.GetTimeline(&params, c)
	if err != nil {
		c.Logger.Error("error getting timeline", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	err = render.RenderJson(w, r, response)
	if err != nil {
		c.Logger.Error("error rendering timeline response", "error", err)
	}

	cacheHandle.Set(cacheContext["key"].(string), response, cache.NoExpiration)
}

func ServeTimelineBuckets(w http.ResponseWriter, r *http.Request) {
	c := r.Context().Value(ConfigKey{}).(Conf)
	params := r.Context().Value(ParamsKey{}).(FilterParams)
	buckets, err := queries.GetTimelineBuckets(&params, c)
	if err != nil {
		c.Logger.Error("error getting timeline buckets", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if err := render.RenderJson(w, r, buckets); err != nil {
		c.Logger.Error("error rendering timeline buckets", "error", err)
	}
}

func ServeTimelineBucket(w http.ResponseWriter, r *http.Request) {
	c := r.Context().Value(ConfigKey{}).(Conf)
	params := r.Context().Value(ParamsKey{}).(FilterParams)
	month := r.URL.Query().Get("month")
	start, end, err := timezone.MonthRange(month, timezone.Location(params.Timezone))
	if err != nil {
		http.Error(w, "month must use YYYY-MM", http.StatusBadRequest)
		return
	}
	params.From = start.Format(database.MediaDateLayout)
	// The query uses an inclusive upper bound and capture dates have millisecond precision.
	params.To = end.Add(-time.Millisecond).Format(database.MediaDateLayout)
	params.Cursor = 0
	if cursor := r.URL.Query().Get("cursor"); cursor != "" {
		if parsedCursor, parseErr := strconv.Atoi(cursor); parseErr == nil && parsedCursor >= 0 {
			params.Cursor = parsedCursor
		}
	}
	params.PageSize = 1000
	response, err := queries.GetTimeline(&params, c)
	if err != nil {
		c.Logger.Error("error getting timeline bucket", "error", err)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	response.Timeline = nil
	if err := render.RenderJson(w, r, response); err != nil {
		c.Logger.Error("error rendering timeline bucket", "error", err)
	}
}
