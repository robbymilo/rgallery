package server

import (
	"net/http"

	cache "github.com/patrickmn/go-cache"
	"github.com/robbymilo/rgallery/pkg/queries"
	"github.com/robbymilo/rgallery/pkg/render"
)

func ServeMemories(w http.ResponseWriter, r *http.Request) {
	params := r.Context().Value(ParamsKey{}).(FilterParams)
	c := r.Context().Value(ConfigKey{}).(Conf)

	cacheContext := r.Context().Value(CacheKey{}).(map[string]interface{})
	cacheHandle := cacheContext["cache"].(*cache.Cache)
	cacheMap, ok := cacheContext["response"].(Memories)
	if ok {
		err := render.RenderJson(w, r, cacheMap)
		if err != nil {
			c.Logger.Error("error rendering cached memories response", "error", err)
		}
		return
	}

	memories := Memories{}

	if c.Memories {
		var err error
		day := cacheContext["day"].(string)
		memories, err = queries.GetMemories(day, params.Timezone, c)
		if err != nil {
			c.Logger.Error("error getting memories", "error", err)
			if err := render.RenderJson(w, r, Memories{}); err != nil {
				c.Logger.Error("error rendering memories", "error", err)
			}
			return
		}
	}

	if err := render.RenderJson(w, r, memories); err != nil {
		c.Logger.Error("error rendering memories", "error", err)
		return
	}

	cacheHandle.Set(cacheContext["key"].(string), memories, cache.NoExpiration)
}
