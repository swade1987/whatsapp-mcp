package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
)

// Outcome says what a registration step did, so setup can tell the user.
type Outcome string

const (
	// Unchanged means the client already had the right entry and nothing was written.
	Unchanged Outcome = "unchanged"
	// Added means the client had no whatsapp entry and one was added.
	Added Outcome = "added"
	// Updated means the client's whatsapp entry pointed elsewhere and was replaced.
	Updated Outcome = "updated"
)

// serverName is the name whatsapp-mcp is registered under in every MCP client.
const serverName = "whatsapp"

// RegisterClaudeCode registers bin with Claude Code for the current user as
// `claude mcp add -s user whatsapp -- <bin> serve`. run executes a command and returns its standard
// output; lookPath finds a command on PATH.
//
// If `claude mcp get whatsapp` shows an entry whose command is bin with the single argument serve,
// nothing changes. If it shows any other command or arguments, the entry is removed from user scope
// and added again, and the outcome is Updated. If that removal fails (the entry lives in another
// scope), nothing is added and the error says how to remove it. If the claude CLI is missing,
// nothing is run and the error names it.
func RegisterClaudeCode(
	run func(name string, args ...string) ([]byte, error), lookPath func(string) (string, error), bin string,
) (Outcome, error) {
	claude, err := lookPath("claude")
	if err != nil {
		return Unchanged, fmt.Errorf("the claude command was not found on PATH, so Claude Code cannot be registered; "+
			"install Claude Code first: %w", err)
	}
	outcome := Added
	if out, err := run(claude, "mcp", "get", serverName); err == nil {
		command, args := parseMCPGet(out)
		if command == bin && args == "serve" {
			return Unchanged, nil
		}
		if _, err := run(claude, "mcp", "remove", "-s", "user", serverName); err != nil {
			return Unchanged, fmt.Errorf("a whatsapp server running %q is registered with Claude Code outside user scope, "+
				"so it was left alone; "+
				"remove it with `claude mcp remove whatsapp` and run setup again: %w", command, err)
		}
		outcome = Updated
	}
	if _, err := run(claude, "mcp", "add", "-s", "user", serverName, "--", bin, "serve"); err != nil {
		if outcome == Updated {
			return Unchanged, fmt.Errorf("the old whatsapp entry was removed from Claude Code, but adding the new one failed; "+
				"run setup again: claude mcp add: %w", err)
		}
		return Unchanged, fmt.Errorf("claude mcp add: %w", err)
	}
	return outcome, nil
}

// parseMCPGet reads the Command and Args lines from `claude mcp get` output. Either is empty if absent.
func parseMCPGet(out []byte) (command, args string) {
	for _, line := range strings.Split(string(out), "\n") {
		line = strings.TrimSpace(line)
		if v, ok := strings.CutPrefix(line, "Command:"); ok {
			command = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "Args:"); ok {
			args = strings.TrimSpace(v)
		}
	}
	return command, args
}

// RegisterJSONClient sets mcpServers.whatsapp to {"command": bin, "args": ["serve"]} in the JSON
// config at configPath, as used by Claude Desktop and Cursor. Every other key is kept. The file is
// created (mode 0600) if missing; an existing file keeps its mode, and a symlink is followed so the
// file it points to is updated. A file that cannot be parsed as a JSON object is left untouched and
// the error names it. The outcome is Unchanged when the entry was already correct and nothing was
// written, Updated when an existing whatsapp entry was replaced, and Added otherwise.
func RegisterJSONClient(configPath, bin string) (Outcome, error) {
	target, existing, mode, err := readConfig(configPath)
	if err != nil {
		return Unchanged, err
	}
	root := map[string]json.RawMessage{}
	if len(bytes.TrimSpace(existing)) > 0 {
		if root, err = decodeObject(existing); err != nil {
			return Unchanged, fmt.Errorf("%s was left unchanged because it could not be read as a JSON object (%v); "+
				"fix or move it and run setup again",
				configPath, err)
		}
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := root["mcpServers"]; ok {
		if servers, err = decodeObject(raw); err != nil {
			return Unchanged, fmt.Errorf("%s was left unchanged because its mcpServers entry could not be read as a JSON object (%v)",
				configPath, err)
		}
	}
	want := map[string]any{"command": bin, "args": []string{"serve"}}
	existingEntry, had := servers[serverName]
	if had && sameJSON(existingEntry, want) {
		return Unchanged, nil
	}
	if servers[serverName], err = json.Marshal(want); err != nil {
		return Unchanged, err
	}
	if root["mcpServers"], err = encode(servers, ""); err != nil {
		return Unchanged, err
	}
	out, err := encode(root, "  ")
	if err != nil {
		return Unchanged, err
	}
	if err := writeAtomic(target, append(out, '\n'), mode); err != nil {
		return Unchanged, fmt.Errorf("write %s: %w", configPath, err)
	}
	if had {
		return Updated, nil
	}
	return Added, nil
}

// readConfig resolves configPath through any symlink and reads it. A missing file reads as empty,
// with mode 0600 for when it is created.
func readConfig(configPath string) (target string, data []byte, mode os.FileMode, err error) {
	target, err = filepath.EvalSymlinks(configPath)
	if errors.Is(err, os.ErrNotExist) {
		return configPath, nil, 0o600, nil
	}
	if err != nil {
		return "", nil, 0, fmt.Errorf("resolve %s: %w", configPath, err)
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", nil, 0, fmt.Errorf("stat %s: %w", configPath, err)
	}
	data, err = os.ReadFile(target)
	if err != nil {
		return "", nil, 0, fmt.Errorf("read %s: %w", configPath, err)
	}
	return target, data, info.Mode().Perm(), nil
}

// decodeObject decodes data, failing unless it is a JSON object.
func decodeObject(data []byte) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, errors.New("found null")
	}
	return m, nil
}

// sameJSON reports whether raw decodes to the same value as want.
func sameJSON(raw json.RawMessage, want any) bool {
	if raw == nil {
		return false
	}
	var got, norm any
	b, err := json.Marshal(want)
	if err != nil || json.Unmarshal(b, &norm) != nil || json.Unmarshal(raw, &got) != nil {
		return false
	}
	return reflect.DeepEqual(got, norm)
}

// encode marshals v without HTML escaping, so characters such as & and < in other entries are kept as written.
func encode(v any, indent string) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", indent)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(buf.Bytes(), "\n"), nil
}

// writeAtomic replaces path with data via a temporary file in the same directory, so a crash part-way
// through never leaves a truncated config.
func writeAtomic(path string, data []byte, mode os.FileMode) (err error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	if _, err := tmp.Write(data); err != nil {
		return err
	}
	if err := tmp.Chmod(mode); err != nil {
		return err
	}
	if err := tmp.Sync(); err != nil {
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), path)
}
