package resize

import (
	"bytes"
	"database/sql"
	"errors"
	"image"
	"image/color"
	"image/jpeg"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/robbymilo/rgallery/pkg/config"
	"github.com/robbymilo/rgallery/pkg/database"
)

func TestRegenerateThumbnailsProcessesMediaIDsInParallel(t *testing.T) {
	root := t.TempDir()
	c := Conf{Data: root, Media: root, Cache: filepath.Join(root, "cache"), Quality: 60, Logger: slog.Default()}
	database.CreateDB(c)
	db, err := sql.Open("sqlite", database.NewSqlConnectionString(c))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("closing test database: %v", err)
		}
	})
	if _, err := db.Exec(`INSERT INTO media (hash, path, width, height, mediatype, date, modified, subject)
		VALUES (1, 'photo.jpg', 200, 200, 'image', '2025-01-01T00:00:00.000Z', '2025-01-01T00:00:00.000Z', '[]'),
		       (2, 'photo.jpg', 200, 200, 'image', '2025-01-01T00:00:00.000Z', '2025-01-01T00:00:00.000Z', '[]'),
		       (3, 'bad.jpg', 200, 200, 'image', '', '', '[]')`); err != nil {
		t.Fatal(err)
	}

	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, image.NewRGBA(image.Rect(0, 0, 16, 16)), nil); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "photo.jpg"), jpegData.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	bothStarted := make(chan struct{})
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if requests.Add(1) == 2 {
			close(bothStarted)
		}
		select {
		case <-bothStarted:
			_, _ = w.Write(jpegData.Bytes())
		case <-time.After(5 * time.Second):
			http.Error(w, "media IDs did not overlap", http.StatusGatewayTimeout)
		}
	}))
	defer service.Close()

	c.ResizeService = service.URL
	if err := RegenerateThumbnails([]uint32{1, 2, 1, 3}, c); err == nil || !strings.Contains(err.Error(), "media ID 3") {
		t.Fatalf("expected a lookup error for media ID 3, got %v", err)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("resize requests = %d, want 2", got)
	}
	for _, id := range []uint32{1, 2} {
		if _, err := os.Stat(CreateThumbFilePath(id, 200, c)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestGenerateThumbsRequestsRemoteSizesInParallel(t *testing.T) {
	root := t.TempDir()
	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, image.NewRGBA(image.Rect(0, 0, 16, 16)), nil); err != nil {
		t.Fatal(err)
	}
	original, err := os.ReadFile("../../testdata/media/icc/20241107-IMG_4364.heif")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "photo.heif"), original, 0600); err != nil {
		t.Fatal(err)
	}
	var conversions atomic.Int32
	SetExternalProcessObserver(func() { conversions.Add(1) })
	t.Cleanup(func() { SetExternalProcessObserver(nil) })

	var requests atomic.Int32
	bothStarted := make(chan struct{})
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, err := io.Copy(io.Discard, r.Body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if requests.Add(1) == 2 {
			close(bothStarted)
		}
		select {
		case <-bothStarted:
			_, _ = w.Write(jpegData.Bytes())
		case <-time.After(5 * time.Second):
			http.Error(w, "resize requests did not overlap", http.StatusGatewayTimeout)
		}
	}))
	defer service.Close()

	c := Conf{Media: root, Cache: filepath.Join(root, "cache"), ResizeService: service.URL, Quality: 60, Logger: slog.Default()}
	media := Media{Path: "photo.heif", Hash: 42, Type: "image", Width: 400}
	if _, err := GenerateThumbs(filepath.Join(root, "unused.jpg"), media, []int{200, 400, 400}, c); err != nil {
		t.Fatal(err)
	}
	if got := requests.Load(); got != 2 {
		t.Fatalf("resize requests = %d, want 2", got)
	}
	if got := conversions.Load(); got != 1 {
		t.Fatalf("HEIF conversions = %d, want 1", got)
	}
	for _, size := range []int{200, 400} {
		data, err := os.ReadFile(CreateThumbFilePath(media.Hash, size, c))
		if err != nil {
			t.Fatal(err)
		}
		if len(extractJPEGICCProfile(data)) == 0 {
			t.Fatalf("cached width %d is missing the source ICC profile", size)
		}
	}
}

// Bounds blocks the first resize until another resize starts reading the image.
type overlappingImage struct {
	image.Image
	calls   atomic.Int32
	started chan struct{}
	timeout <-chan time.Time
	missed  atomic.Bool
}

func (img *overlappingImage) Bounds() image.Rectangle {
	switch img.calls.Add(1) {
	case 1:
		select {
		case <-img.started:
		case <-img.timeout:
			img.missed.Store(true)
		}
	case 2:
		close(img.started)
	}
	return img.Image.Bounds()
}

func TestGenerateThumbsFromImageBuildsOneDecodedSourceIntoPyramid(t *testing.T) {
	root := t.TempDir()
	c := Conf{Cache: filepath.Join(root, "cache"), Quality: 90}
	media := Media{Hash: 42, Width: 800, Height: 400, Type: "image"}
	img := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x % 255), G: uint8(y % 255), B: 80, A: 255})
		}
	}

	deadline := time.NewTimer(5 * time.Second)
	defer deadline.Stop()
	source := &overlappingImage{Image: img, started: make(chan struct{}), timeout: deadline.C}
	count, err := GenerateThumbsFromImage(source, media, []int{200, 400, 800}, c)
	if err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("generated count = %d, want 3", count)
	}
	if source.missed.Load() {
		t.Fatal("local resize operations did not overlap")
	}

	for _, size := range []int{200, 400, 800} {
		path := CreateThumbFilePath(media.Hash, size, c)
		file, err := os.Open(path)
		if err != nil {
			t.Fatalf("open size %d: %v", size, err)
		}
		decoded, err := jpeg.Decode(file)
		_ = file.Close()
		if err != nil {
			t.Fatalf("decode size %d: %v", size, err)
		}
		if got := decoded.Bounds().Dx(); got != size {
			t.Fatalf("size %d width = %d, want %d", size, got, size)
		}
	}
}

func TestGenerateWidthsReportsEveryFailedWidth(t *testing.T) {
	failure := errors.New("resize failed")
	_, err := generateWidths([]int{200, 400}, func(int) error { return failure })
	if !errors.Is(err, failure) || !strings.Contains(err.Error(), "width 200") || !strings.Contains(err.Error(), "width 400") {
		t.Fatalf("expected errors for both widths, got %v", err)
	}
}

func TestGenerateThumbsWritesAtomicOutput(t *testing.T) {
	root := t.TempDir()
	c := Conf{Cache: filepath.Join(root, "cache"), Quality: 90}
	media := Media{Hash: 7, Width: 400, Height: 400, Type: "image"}
	img := image.NewRGBA(image.Rect(0, 0, 400, 400))

	if _, err := GenerateThumbsFromImage(img, media, []int{200}, c); err != nil {
		t.Fatal(err)
	}

	entries, err := os.ReadDir(filepath.Join(config.CachePath(c), "200"))
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if len(entry.Name()) >= 8 && entry.Name()[:8] == ".rgaller" {
			t.Fatalf("temporary thumbnail %q was left behind", entry.Name())
		}
	}
}

func TestThumbnailWorkerCountIsBounded(t *testing.T) {
	workers := ThumbnailWorkerCount(Conf{})
	if workers < 1 || workers > 4 {
		t.Fatalf("worker count = %d, want range 1..4", workers)
	}
	if workers := ThumbnailWorkerCount(Conf{ResizeService: "http://resizer"}); workers != 2 {
		t.Fatalf("remote worker count = %d, want 2", workers)
	}
}

func TestHandleResizeReportsZeroWhenPreGenerationIsDisabled(t *testing.T) {
	root := t.TempDir()
	c := Conf{Cache: filepath.Join(root, "cache"), PreGenerateThumb: false}
	media := Media{Path: "photo.jpg", Hash: 42, Width: 800, Height: 400, Type: "image"}

	count, err := HandleResize(true, media, c)
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("generated count = %d, want 0", count)
	}
	if _, err := os.Stat(config.CachePath(c)); !os.IsNotExist(err) {
		t.Fatalf("thumbnail cache was created: %v", err)
	}
}

func TestRenderThumbnailFromPathDoesNotWriteCache(t *testing.T) {
	root := t.TempDir()
	mediaPath := filepath.Join(root, "photo.jpg")
	cachePath := filepath.Join(root, "cache")
	c := Conf{Cache: cachePath, Quality: 90}
	media := Media{Hash: 42, Width: 800, Height: 400, Type: "image"}

	img := image.NewRGBA(image.Rect(0, 0, 800, 400))
	file, err := os.Create(mediaPath)
	if err != nil {
		t.Fatal(err)
	}
	if err := jpeg.Encode(file, img, &jpeg.Options{Quality: 90}); err != nil {
		_ = file.Close()
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	data, err := RenderThumbnailFromPath(mediaPath, media, 200, c)
	if err != nil {
		t.Fatal(err)
	}
	if len(data) == 0 {
		t.Fatal("rendered thumbnail is empty")
	}
	if _, err := os.Stat(CreateThumbFilePath(media.Hash, 200, c)); !os.IsNotExist(err) {
		t.Fatalf("uncached render wrote a thumbnail: %v", err)
	}
}
