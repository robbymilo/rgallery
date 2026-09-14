package config

import (
	"html/template"
	"log/slog"
	"os"
	"path/filepath"

	"github.com/robbymilo/rgallery/pkg/types"
	cli "github.com/urfave/cli/v2"
	yaml "gopkg.in/yaml.v3"
)

type Meta = types.Meta
type Media = types.Media
type Conf = types.Conf

func CachePath(c Conf) string {
	cache_path, err := filepath.Abs(c.Cache)
	if err != nil {
		c.Logger.Error("error parsing cache dir", "error", err)
	}

	return cache_path
}

func MediaPath(c Conf) string {
	media_path, err := filepath.Abs(c.Media)
	if err != nil {
		c.Logger.Error("error parsing media dir", "error", err)
	}

	return media_path
}

// GetConf returns a Conf struct from the config file, cli flags, and env vars.
func GetConf(cCtx cli.Context, Commit, Tag string) Conf {
	var c Conf

	c.Logger = slog.New(slog.NewTextHandler(os.Stdout, nil))

	// Each subcommand declares its own flags so they can be passed after its
	// name. Use the closest context that supplied a value before using defaults.
	flagContexts := make(map[string]*cli.Context)
	for _, ctx := range cCtx.Lineage() {
		for _, name := range ctx.LocalFlagNames() {
			if flagContexts[name] == nil {
				flagContexts[name] = ctx
			}
		}
	}
	flagContext := func(name string) *cli.Context {
		if ctx := flagContexts[name]; ctx != nil {
			return ctx
		}
		return &cCtx
	}

	configPath := flagContext("config").String("config")

	if _, err := os.Stat(configPath); err == nil {
		data, err := os.ReadFile(configPath)
		if err != nil {
			c.Logger.Error("Failed to read config file", "error", err)
		} else {

			err := yaml.Unmarshal(data, &c)
			if err != nil {
				c.Logger.Error("Error parsing YAML file", "error", err)
				os.Exit(1)
				return c
			}

			c.Logger.Info("Parsed config file at " + configPath)
		}
	}

	c.Cache = flagContext("cache").String("cache")
	c.Data = flagContext("data").String("data")
	c.Dev = flagContext("dev").Bool("dev")
	c.DisableAuth = flagContext("disable-auth").Bool("disable-auth")
	c.LocationService = flagContext("location-service").String("location-service")
	c.LocationDataset = flagContext("location-dataset").String("location-dataset")
	c.IncludeOriginals = flagContext("include-originals").Bool("include-originals")
	c.Media = flagContext("media").String("media")
	c.Memories = flagContext("memories").Bool("memories")
	c.PreGenerateThumb = flagContext("pregenerate-thumbs").Bool("pregenerate-thumbs")
	c.Quality = flagContext("quality").Int("quality")
	c.TranscodeResolution = flagContext("transcode-resolution").Int("transcode-resolution")
	c.Transcode = videoConf(flagContext)
	c.ResizeService = flagContext("resize_service").String("resize_service")
	c.SessionLength = flagContext("session-length").Int("session-length")
	c.TileServer = flagContext("tile-server").String("tile-server")

	c.Meta = Meta{
		Commit:     Commit,
		CustomHTML: template.HTML(c.CustomHTML),
		Tag:        Tag,
	}

	return c
}

func videoConf(flagContext func(string) *cli.Context) types.TranscodeConfig {
	return types.TranscodeConfig{
		Profile: flagContext("transcode-quality").String("transcode-quality"), Mode: flagContext("transcode-mode").String("transcode-mode"),
		Encoder: flagContext("transcode-encoder").String("transcode-encoder"), Device: flagContext("transcode-device").String("transcode-device"),
		CRF: flagContext("transcode-crf").Int("transcode-crf"), Preset: flagContext("transcode-preset").String("transcode-preset"),
		MaxRate: flagContext("transcode-maxrate").Int("transcode-maxrate"), AudioBitrate: flagContext("transcode-audio-bitrate").Int("transcode-audio-bitrate"),
		Workers: flagContext("transcode-workers").Int("transcode-workers"), CacheMB: flagContext("transcode-cache-mb").Int("transcode-cache-mb"),
	}
}
