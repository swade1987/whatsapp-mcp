package common

// NAME of the App
var NAME = "whatsapp-mcp"

// SUMMARY of the Version. The real value is stamped at build time by ldflags (.goreleaser.yaml for
// releases, the Makefile install target locally); this placeholder marks an unstamped build.
var SUMMARY = "v0.0.0-dev"

// BRANCH of the Version
var BRANCH = "dev"

// VERSION of Release
var VERSION = "0.0.0-dev"

var COMMIT = "dirty"

// AppVersion --
var AppVersion AppVersionInfo

// AppVersionInfo --
type AppVersionInfo struct {
	Name    string
	Version string
	Branch  string
	Summary string
	Commit  string
}

func init() {
	AppVersion = AppVersionInfo{
		Name:    NAME,
		Version: VERSION,
		Branch:  BRANCH,
		Summary: SUMMARY,
		Commit:  COMMIT,
	}
}
