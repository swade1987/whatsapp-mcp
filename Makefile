initialise:
	pre-commit --version || brew install pre-commit
	pre-commit install --install-hooks
	pre-commit run -a

# Builds the release archives into dist/ the way the release-snapshot check does, without signing
# or publishing.
build:
	goreleaser release --snapshot --clean --skip=sign,publish

BIN_DIR := $(or $(shell go env GOBIN),$(shell go env GOPATH)/bin)

# Stamp a local install with the version it was built from, the way goreleaser stamps a release
# (.goreleaser.yml); without these ldflags the binary reports the placeholder in pkg/common.
MODULE = $(shell go list -m)
GIT_SUMMARY = $(shell git describe --tags --always --dirty)
GIT_TAG = $(shell git describe --tags --abbrev=0 2>/dev/null)
GIT_BRANCH = $(shell git rev-parse --abbrev-ref HEAD)
GIT_COMMIT = $(shell git rev-parse HEAD)
VERSION_LDFLAGS = -X '$(MODULE)/pkg/common.SUMMARY=$(GIT_SUMMARY)' \
	-X '$(MODULE)/pkg/common.BRANCH=$(GIT_BRANCH)' \
	-X '$(MODULE)/pkg/common.VERSION=$(GIT_TAG)' \
	-X '$(MODULE)/pkg/common.COMMIT=$(GIT_COMMIT)'

install:
	CGO_ENABLED=1 go install -ldflags "$(VERSION_LDFLAGS)" .

register:
	claude mcp add -s user whatsapp -- "$(BIN_DIR)/whatsapp-mcp" serve

STATE_DIR = $$HOME/Library/Application Support/whatsapp-mcp
MODEL = $(STATE_DIR)/models/ggml-large-v3-turbo.bin
MODEL_URL = https://huggingface.co/ggerganov/whisper.cpp/resolve/5359861c739e955e79d9a303bcbc70fb988958b1/ggml-large-v3-turbo.bin

# The state directory holds transcripts of the user's messages, so it is private (0700) even if it
# already exists. The model downloads to a .part file and is renamed only once complete, so a
# failed download never leaves a truncated model in place; an existing model is not fetched again.
model:
	mkdir -p -m 700 "$(STATE_DIR)" "$(STATE_DIR)/models"
	chmod 700 "$(STATE_DIR)" "$(STATE_DIR)/models"
	@if [ -f "$(MODEL)" ]; then \
		echo "model already present: $(MODEL)"; \
	else \
		curl -L --fail -o "$(MODEL).part" "$(MODEL_URL)" && mv "$(MODEL).part" "$(MODEL)"; \
	fi

LAUNCHER = $(STATE_DIR)/whatsapp-mcp-backup
AGENT_LABEL = com.swade1987.whatsapp-mcp.backup
AGENT_PLIST = $$HOME/Library/LaunchAgents/$(AGENT_LABEL).plist

# Installs the hourly backup job. macOS ties Full Disk Access to the exact launcher file, so the
# launcher is built only if absent: reinstalling whatsapp-mcp must not void the grant. To rebuild
# it on purpose, move the old one aside first, then grant Full Disk Access to the new one.
backup-agent:
	mkdir -p -m 700 "$(STATE_DIR)"
	chmod 700 "$(STATE_DIR)"
	@if [ -e "$(LAUNCHER)" ]; then \
		echo "launcher already present, kept (its Full Disk Access grant is tied to this file): $(LAUNCHER)"; \
	else \
		CGO_ENABLED=0 go build -trimpath -ldflags "-X main.target=$(BIN_DIR)/whatsapp-mcp" -o "$(LAUNCHER)" ./cmd/whatsapp-mcp-backup; \
	fi
	mkdir -p "$$HOME/Library/LaunchAgents"
	sed -e "s|@LAUNCHER@|$(LAUNCHER)|" -e "s|@LOG@|$(STATE_DIR)/backup.log|" -e "s|@HOME@|$$HOME|" \
		launchd/$(AGENT_LABEL).plist.in > "$(AGENT_PLIST)"
	plutil -lint "$(AGENT_PLIST)"
	launchctl bootout gui/$$(id -u)/$(AGENT_LABEL) 2>/dev/null || true
	launchctl bootstrap gui/$$(id -u) "$(AGENT_PLIST)"

# Runs the job now, restarting it if it is already running.
backup-now:
	launchctl kickstart -k gui/$$(id -u)/$(AGENT_LABEL)
