package server

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"github.com/go-chi/chi"
	"github.com/robbymilo/rgallery/pkg/resize"
)

// ServeThumbnail passes the thumbnail request from the router to the handler.
func ServeThumbnail(w http.ResponseWriter, r *http.Request) {
	c := r.Context().Value(ConfigKey{}).(Conf)
	// get image hash and size from request
	h, err := DecodeURL(chi.URLParam(r, "hash"))
	if err != nil {
		c.Logger.Error("error decoding hash", "error", err)
	}
	hash := GetHash(h)
	size, err := strconv.Atoi(chi.URLParam(r, "size"))
	if err != nil {
		c.Logger.Error("error reading thumb size", "err", err)
	}

	// get image from the handler
	p := resize.CreateThumbFilePath(hash, size, c)
	modTime := time.Now()
	var content io.ReadSeeker
	cached, err := os.Open(p)
	switch {
	case err == nil:
		defer func() { _ = cached.Close() }()
		var info os.FileInfo
		info, err = cached.Stat()
		if err == nil {
			modTime = info.ModTime()
			content = cached
		}
	case errors.Is(err, os.ErrNotExist):
		var file []byte
		file, err = resize.HandleThumb(hash, size, c)
		content = bytes.NewReader(file)
	}

	// serve a 404 if not found
	if err != nil {
		c.Logger.Error("error loading thumb", "hash", hash, "size", size, "error", err)
		w.WriteHeader(http.StatusNotFound)
		_, err = w.Write([]byte("404\n"))
		if err != nil {
			c.Logger.Error("error writing thumbnail 404 response:", "err", err)
		}
		return
	}

	// serve the image
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "private, max-age=0, must-revalidate")
	http.ServeContent(w, r, "thumbnail", modTime, content)

}

func fileExists(path string) bool {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return false
	}

	return true
}
