package rgallery

import (
	"testing"

	"github.com/robbymilo/rgallery/pkg/config"
	"github.com/stretchr/testify/require"
	cli "github.com/urfave/cli/v2"
)

func TestCLIFlagPrecedence(t *testing.T) {
	t.Setenv("RGALLERY_RESIZE_SERVICE", "http://environment")

	tests := []struct {
		name        string
		args        []string
		data        string
		resize      string
		preGenerate bool
	}{
		{
			name:        "defaults and environment",
			args:        []string{"regenerate-thumbnails", "42"},
			data:        "./data",
			resize:      "http://environment",
			preGenerate: true,
		},
		{
			name:   "global flags override defaults and environment",
			args:   []string{"--data", "global-data", "--resize_service", "http://global", "--pregenerate-thumbs=false", "regenerate-thumbnails", "42"},
			data:   "global-data",
			resize: "http://global",
		},
		{
			name:   "subcommand flags override global flags",
			args:   []string{"--data", "global-data", "--resize_service", "http://global", "regenerate-thumbnails", "--data", "command-data", "--resize_service=", "--pregenerate-thumbs=false", "42"},
			data:   "command-data",
			resize: "",
		},
		{
			name:        "nested command inherits the nearest explicit flag",
			args:        []string{"--data", "global-data", "users", "--data", "users-data", "list"},
			data:        "users-data",
			resize:      "http://environment",
			preGenerate: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			action := func(ctx *cli.Context) error {
				c := config.GetConf(*ctx, "", "")
				require.Equal(t, tt.data, c.Data)
				require.Equal(t, tt.resize, c.ResizeService)
				require.Equal(t, tt.preGenerate, c.PreGenerateThumb)
				return nil
			}
			app := &cli.App{
				Flags: cliFlags(true),
				Commands: []*cli.Command{
					{Name: "regenerate-thumbnails", Flags: cliFlags(false), Action: action},
					{Name: "users", Flags: cliFlags(false), Subcommands: []*cli.Command{
						{Name: "list", Flags: cliFlags(false), Action: action},
					}},
				},
			}
			require.NoError(t, app.Run(append([]string{"rgallery"}, tt.args...)))
		})
	}
}
