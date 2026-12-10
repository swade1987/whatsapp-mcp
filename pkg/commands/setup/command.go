package setup

import (
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/urfave/cli/v2"

	"github.com/swade1987/whatsapp-mcp/pkg/common"
	"github.com/swade1987/whatsapp-mcp/pkg/draft/ax"
	pkgsetup "github.com/swade1987/whatsapp-mcp/pkg/setup"
	"github.com/swade1987/whatsapp-mcp/pkg/store"
	"github.com/swade1987/whatsapp-mcp/pkg/transcribe"
)

// Execute is the CLI action. Ctrl-C cancels the context, which stops a download and removes its
// partial file. Errors are printed plainly rather than as a log line.
func Execute(c *cli.Context) error {
	ctx, stop := signal.NotifyContext(c.Context, os.Interrupt, syscall.SIGTERM)
	defer stop()
	home, err := os.UserHomeDir()
	if err != nil {
		return cli.Exit("whatsapp-mcp setup: "+err.Error(), 1)
	}
	bin, err := binPath(os.Args[0], exec.LookPath)
	if err != nil {
		return cli.Exit("whatsapp-mcp setup: "+err.Error(), 1)
	}
	env := &Env{
		Out:             c.App.Writer,
		Home:            home,
		Bin:             bin,
		Launcher:        launcherSource(bin),
		Euid:            os.Geteuid(),
		AppDirs:         []string{"/Applications", filepath.Join(home, "Applications")},
		LookPath:        exec.LookPath,
		Run:             execRunner(ctx),
		Launchctl:       commandFunc(ctx, "/bin/launchctl"),
		ModelURL:        pkgsetup.ModelURL,
		GetModel:        pkgsetup.GetModel,
		CanReadWhatsApp: hasFullDiskAccess(store.DefaultContainerDir()),
		Trusted:         ax.Trusted,
	}
	err = Run(ctx, env, Options{
		Clients:     c.StringSlice("client"),
		SkipModel:   c.Bool("skip-model"),
		SkipClients: c.Bool("skip-clients"),
		SkipBackup:  c.Bool("skip-backup"),
		StateDir:    c.String("state-dir"),
	})
	if err != nil {
		return cli.Exit("whatsapp-mcp setup: "+err.Error(), 1)
	}
	return nil
}

func init() {
	common.RegisterCommand(&cli.Command{
		Name:  "setup",
		Usage: "download the transcription model, register with your MCP clients and install the hourly backup",
		Description: "Sets up whatsapp-mcp for your user account, then lists the macOS permissions left to grant. " +
			"Run it as yourself, not with sudo. Running it again changes nothing that is already set up.",
		Before: common.Before,
		Flags: append(common.Flags(),
			&cli.StringSliceFlag{Name: "client", Usage: "set up only this client (claude-code, claude-desktop or cursor); " +
				"repeat for more. By default every client found on this Mac is set up"},
			&cli.BoolFlag{Name: "skip-model", Usage: "do not download the Whisper model (about 1.6 GB) used to transcribe voice notes"},
			&cli.BoolFlag{Name: "skip-clients", Usage: "do not register with any MCP client"},
			&cli.BoolFlag{Name: "skip-backup", Usage: "do not install the hourly backup job"},
			&cli.StringFlag{Name: "state-dir", Usage: "where the model, backup and transcripts live",
				Value: transcribe.DefaultConfig().StateDir},
		),
		Action: Execute,
	})
}
