package setup

import (
	"errors"
	"fmt"
	"os"

	"github.com/swade1987/whatsapp-mcp/launchd"
	"github.com/swade1987/whatsapp-mcp/pkg/localhttp"
)

// ServerAgentLabel is the launchd label of the job that keeps the HTTP server running.
const ServerAgentLabel = "com.swade1987.whatsapp-mcp.server"

var serverAgent = &agent{
	label: ServerAgentLabel, launcher: localhttp.LauncherName, log: "server.log",
	template: launchd.ServerPlist, what: "server job",
}

// InstallServerAgent installs the job that keeps `whatsapp-mcp serve --http` running, and returns the
// launcher's path. copied reports whether the launcher was copied in this call, in which case it
// needs its permissions granted.
//
// It works as InstallBackupAgent does, with the launcher at <stateDir>/whatsapp-mcp-server (a copy of
// the backup launcher, which runs the server because of that name) and the job file rendered from
// launchd.ServerPlist. Once the job is loaded it is restarted with `launchctl kickstart -k`, so that
// rerunning setup after `brew upgrade` replaces a server still running the old whatsapp-mcp. If only
// that restart fails, the job stays installed and the error says how to restart it.
func InstallServerAgent(
	launchctl func(args ...string) error, launcherSrc, stateDir, home string,
) (launcherPath string, copied bool, err error) {
	launcherPath, copied, err = serverAgent.install(stateDir, launcherSrc, home, launchctl)
	if err != nil {
		return launcherPath, copied, err
	}
	if err := launchctl("kickstart", "-k", serverAgent.target()); err != nil {
		return launcherPath, copied, fmt.Errorf("the server job is installed but restarting it failed: %w; restart it with "+
			"`launchctl kickstart -k %s`", err, serverAgent.target())
	}
	return launcherPath, copied, nil
}

// UninstallServerAgent stops the server job and removes its job file. The launcher in the state
// directory is kept, so a later install finds it with its permissions still granted. A job that was
// not loaded, or a job file that is already gone, is not an error.
func UninstallServerAgent(launchctl func(args ...string) error, home string) error {
	_ = launchctl("bootout", serverAgent.target()) // fails when the job is not loaded, which is fine
	path := serverAgent.plistPath(home)
	if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove %s: %w", path, err)
	}
	return nil
}

// ServerAgentTarget is the server job's launchd service target, as `launchctl kickstart -k` takes it.
func ServerAgentTarget() string { return serverAgent.target() }
