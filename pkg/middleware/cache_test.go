package middleware

import (
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestCalendarResponseCacheKey(t *testing.T) {
	before := time.Date(2025, 6, 1, 21, 59, 0, 0, time.UTC)
	after := before.Add(time.Minute)
	request := httptest.NewRequest("GET", "/api/memories", nil)
	params := FilterParams{Timezone: "Europe/Ljubljana"}
	key, day := responseCacheKey(request, params, before)
	require.Equal(t, "2025-06-01", day)
	nextKey, day := responseCacheKey(request, params, after)
	require.Equal(t, "2025-06-02", day)
	require.NotEqual(t, key, nextKey)

	params.Date = "2024-02-29"
	key, day = responseCacheKey(request, params, before)
	nextKey, _ = responseCacheKey(request, params, after)
	require.Equal(t, "2024-02-29", day)
	require.Equal(t, key, nextKey)

	request = httptest.NewRequest("GET", "/api/timeline", nil)
	key, _ = responseCacheKey(request, params, before)
	nextKey, _ = responseCacheKey(request, FilterParams{Timezone: "UTC"}, before)
	require.NotEqual(t, key, nextKey)
	nextKey, _ = responseCacheKey(request, FilterParams{Timezone: "Local"}, before)
	utcKey, _ := responseCacheKey(request, FilterParams{Timezone: "UTC"}, before)
	require.Equal(t, utcKey, nextKey)
}
