package resize

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateSingleThumbPreservesJPEGICCProfile(t *testing.T) {
	const fixture = "../../testdata/media/icc/IMG_20260923_105453818.jpg"
	originalProfile, err := readJPEGICCProfile(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if len(originalProfile) == 0 {
		t.Fatal("fixture has no embedded ICC profile")
	}

	cache := t.TempDir()
	media := Media{Hash: 42, Width: 940, Type: "image"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	thumbnail, err := GenerateSingleThumb(fixture, media, 400, Conf{Cache: cache, Quality: 90, Logger: logger})
	if err != nil {
		t.Fatalf("generate thumbnail: %v", err)
	}

	thumbnailProfile := extractJPEGICCProfile(thumbnail)
	if !bytes.Equal(thumbnailProfile, originalProfile) {
		t.Fatalf("thumbnail ICC profile differs from source: got %d bytes, want %d", len(thumbnailProfile), len(originalProfile))
	}

	cached, err := os.ReadFile(filepath.Join(cache, "400", "42.jpg"))
	if err != nil {
		t.Fatalf("read cached thumbnail: %v", err)
	}
	if !bytes.Equal(extractJPEGICCProfile(cached), originalProfile) {
		t.Fatal("cached thumbnail does not preserve the source ICC profile")
	}
}

func TestGenerateSingleThumbPreservesHEIFICCProfile(t *testing.T) {
	const fixture = "../../testdata/media/icc/20241107-IMG_4364.heif"
	converted, err := saveTempHeic(fixture)
	if err != nil {
		t.Fatalf("convert HEIF fixture: %v", err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(filepath.Dir(converted)); err != nil {
			t.Error(err)
		}
	})

	originalProfile, err := readJPEGICCProfile(converted)
	if err != nil {
		t.Fatal(err)
	}
	if len(originalProfile) == 0 {
		t.Fatal("HEIF fixture conversion has no embedded ICC profile")
	}

	cache := t.TempDir()
	media := Media{Hash: 43, Width: 840, Type: "image"}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	thumbnail, err := GenerateSingleThumb(fixture, media, 400, Conf{Cache: cache, Quality: 90, Logger: logger})
	if err != nil {
		t.Fatalf("generate thumbnail: %v", err)
	}

	if thumbnailProfile := extractJPEGICCProfile(thumbnail); !bytes.Equal(thumbnailProfile, originalProfile) {
		t.Fatalf("thumbnail ICC profile differs from HEIF source: got %d bytes, want %d", len(thumbnailProfile), len(originalProfile))
	}

	cached, err := os.ReadFile(filepath.Join(cache, "400", "43.jpg"))
	if err != nil {
		t.Fatalf("read cached thumbnail: %v", err)
	}
	if !bytes.Equal(extractJPEGICCProfile(cached), originalProfile) {
		t.Fatal("cached thumbnail does not preserve the HEIF source ICC profile")
	}
}
