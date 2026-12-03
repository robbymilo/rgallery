package middleware

import (
	"context"
	"fmt"
	"net/http"
	"time"

	cache "github.com/patrickmn/go-cache"
	"github.com/robbymilo/rgallery/pkg/timezone"
	"github.com/robbymilo/rgallery/pkg/types"
)

type CacheKey = types.CacheKey

func Cache(cache *cache.Cache) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var ctx context.Context

			var cacheMap = make(map[string]interface{})
			cacheMap["cache"] = cache

			params := r.Context().Value(ParamsKey{}).(FilterParams)
			key, day := responseCacheKey(r, params, time.Now())
			cacheMap["key"] = key
			cacheMap["day"] = day

			response, found := cache.Get(key)
			if found {
				w.Header().Set("Cache-Status", "HIT")
				cacheMap["response"] = response

			} else {
				w.Header().Set("Cache-Status", "MISS")

			}

			ctx = context.WithValue(r.Context(), CacheKey{}, cacheMap)

			next.ServeHTTP(w, r.WithContext(ctx))

		})
	}
}

func responseCacheKey(r *http.Request, params FilterParams, now time.Time) (key, day string) {
	date, dateErr := timezone.ParseDate(params.Date)
	switch r.URL.Path {
	case "/api/memories":
		loc := timezone.Location(params.Timezone)
		localNow := now.In(loc)
		day = localNow.Format(timezone.DateLayout)
		if dateErr == nil {
			day = date.Format(timezone.DateLayout)
		}
		return fmt.Sprintf("%s|%s|%s|%d", r.URL, loc, day, localNow.Year()), day
	case "/api/timeline":
		loc := timezone.Location(params.Timezone)
		day = now.UTC().Format(timezone.DateLayout)
		return fmt.Sprintf("%s|%s|%s", r.URL, loc, day), day
	default:
		day = now.Format(timezone.DateLayout)
		if dateErr == nil {
			day = date.Format(timezone.DateLayout)
		}
		return r.URL.String() + day, day
	}
}
