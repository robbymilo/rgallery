package resize

import (
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"

	"github.com/robbymilo/rgallery/pkg/config"
)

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

	count, err := GenerateThumbsFromImage(img, media, []int{200, 400, 800}, c)
	if err != nil {
		t.Fatal(err)
	}
	if count != 3 {
		t.Fatalf("generated count = %d, want 3", count)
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
	workers := ThumbnailWorkerCount()
	if workers < 1 || workers > 4 {
		t.Fatalf("worker count = %d, want range 1..4", workers)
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
