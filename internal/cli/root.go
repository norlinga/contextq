package cli

import (
	"context"
	"io"
	"runtime/debug"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/norlinga/contextq/internal/fsstore"
	"github.com/norlinga/contextq/internal/mcpserver"
	"github.com/norlinga/contextq/internal/store"
	"github.com/spf13/cobra"
)

// GoReleaser sets releaseVersion for archives. Versioned go installs
// already carry their module version in the executable.
var releaseVersion string

func executableVersion() string {
	if releaseVersion != "" {
		return releaseVersion
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return strings.TrimPrefix(info.Main.Version, "v")
	}
	return "dev"
}

type options struct {
	jsonOutput bool
	configPath string
	rootPath   string
}

func Execute(args []string, stdout, stderr io.Writer) error {
	cmd := NewRootCommand(stdout, stderr)
	cmd.SetArgs(args)
	if err := cmd.Execute(); err != nil {
		opts, ok := cmd.Context().Value(optionsContextKey{}).(*options)
		_ = writeError(stderr, err, ok && opts.jsonOutput)
		return err
	}
	return nil
}

func NewRootCommand(stdout, stderr io.Writer) *cobra.Command {
	opts := &options{}
	cmd := &cobra.Command{
		Use:           "contextq",
		Version:       executableVersion(),
		Short:         "Coordinate local agent work queues",
		SilenceUsage:  true,
		SilenceErrors: true,
	}
	cmd.SetOut(stdout)
	cmd.SetErr(stderr)
	cmd.SetContext(contextWithOptions(context.Background(), opts))
	cmd.PersistentFlags().BoolVar(&opts.jsonOutput, "json", false, "emit machine-readable JSON")
	cmd.PersistentFlags().StringVar(&opts.configPath, "config", "", "path to contextq config file")
	cmd.PersistentFlags().StringVar(&opts.rootPath, "root", "", "filesystem storage root")

	cmd.AddCommand(newQueueCommand(opts, stdout))
	cmd.AddCommand(newItemCommand(opts, stdout))
	cmd.AddCommand(&cobra.Command{
		Use:   "mcp",
		Short: "Serve ContextQ tools over MCP on stdin and stdout",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			st, err := openStore(opts)
			if err != nil {
				return err
			}
			return mcpserver.New(st, cmd.Root().Version).Run(cmd.Context(), &mcp.StdioTransport{})
		},
	})
	return cmd
}

type optionsContextKey struct{}

func contextWithOptions(ctx context.Context, opts *options) context.Context {
	return context.WithValue(ctx, optionsContextKey{}, opts)
}

func openStore(opts *options) (store.Store, error) {
	root, err := storageRoot(opts.rootPath, opts.configPath)
	if err != nil {
		return nil, err
	}
	return fsstore.New(root), nil
}
