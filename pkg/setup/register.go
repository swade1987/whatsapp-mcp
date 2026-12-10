package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Outcome says what a registration step did, so setup can tell the user.
type Outcome string

const (
	// Unchanged means the client already had the right entry and nothing was written.
	Unchanged Outcome = "unchanged"
	// Added means the client had no whatsapp entry and one was added.
	Added Outcome = "added"
	// Updated means the client's whatsapp entry ran another binary and now runs this one.
	Updated Outcome = "updated"
)

const (
	// serverName is the name whatsapp-mcp is registered under in every MCP client.
	serverName = "whatsapp"
	// serveArg is the subcommand every client runs.
	serveArg = "serve"
)

// Runner runs name with args in dir and returns what it wrote to standard output and standard error.
type Runner func(dir, name string, args ...string) (stdout, stderr []byte, err error)

// RegisterClaudeCode registers bin with Claude Code in user scope, as
// `claude mcp add -s user whatsapp -- <bin> serve`. lookPath finds a command on PATH; home is the
// directory `claude mcp get` runs from, because which local-scope entry it reports depends on it.
//
// An existing entry is handled by its scope and contents, as `claude mcp get whatsapp` reports them:
//   - In user scope, running bin with serve as its first argument: unchanged, whatever else it sets.
//   - In user scope, running another binary with exactly `serve`, or with no arguments: removed and added
//     again for bin, keeping its environment variables, and the outcome is Updated.
//   - In user scope, with arguments that do not start with serve: left alone, and the error says so.
//   - In user scope, running another binary with more arguments: left alone, and the error gives the
//     commands to update it by hand. get prints arguments joined by spaces, so an argument that
//     contains a space (such as a path under Application Support) cannot be rebuilt exactly.
//   - In local or project scope: that entry wins over user scope, so the user scope is not touched.
//     If it is stale, the error names its scope and the command to remove it.
//
// If the claude CLI is missing, nothing is run and the error names it. Errors include claude's stderr.
func RegisterClaudeCode(run Runner, lookPath func(string) (string, error), home, bin string) (Outcome, error) {
	claude, err := lookPath("claude")
	if err != nil {
		return Unchanged, fmt.Errorf("the claude command was not found on PATH, so Claude Code cannot be registered; "+
			"install Claude Code first: %w", err)
	}
	out, errOut, err := run(home, claude, "mcp", "get", serverName)
	if err != nil {
		if !bytes.Contains(errOut, []byte("No MCP server named")) {
			return Unchanged, commandError("claude mcp get "+serverName, errOut, err)
		}
		if _, errOut, err := run(home, claude, addArgs(bin, nil)...); err != nil {
			return Unchanged, commandError("claude mcp add", errOut, err)
		}
		return Added, nil
	}

	e := parseMCPGet(out)
	runsServe := e.args == serveArg || strings.HasPrefix(e.args, serveArg+" ")
	switch {
	case e.command == bin && runsServe:
		return Unchanged, nil
	case e.scope != "user":
		return Unchanged, fmt.Errorf("the whatsapp server registered with Claude Code in %s scope runs %q and takes priority over "+
			"user scope, so setup left it alone; remove it with `claude mcp remove whatsapp -s %s` and run setup again",
			e.scope, e.command, e.scope)
	case e.args != "" && !runsServe:
		return Unchanged, fmt.Errorf("the whatsapp server registered with Claude Code runs %q with arguments %q, which do not start "+
			"with %q, so setup cannot tell what it runs and left it alone; remove it with `claude mcp remove whatsapp -s user` "+
			"and run setup again", e.command, e.args, serveArg)
	case e.args != "" && e.args != serveArg:
		return Unchanged, fmt.Errorf("the whatsapp server registered with Claude Code runs %q with arguments %q, so setup left it alone "+
			"rather than guess where one argument ends and the next begins. To update it, run `claude mcp remove whatsapp -s user`, "+
			"then `%s`, and before running that, append your other arguments to it, quoting any that contain spaces: %s "+
			"(the command shows your environment values, as claude mcp get does)",
			e.command, e.args, manualAdd(bin, e.env), strings.TrimPrefix(e.args, serveArg+" "))
	}
	if _, errOut, err := run(home, claude, "mcp", "remove", "-s", "user", serverName); err != nil {
		return Unchanged, commandError("claude mcp remove -s user "+serverName, errOut, err)
	}
	if _, errOut, err := run(home, claude, addArgs(bin, e.env)...); err != nil {
		return Unchanged, fmt.Errorf("the old whatsapp entry was removed from Claude Code, but adding the new one failed; "+
			"run setup again: %w", commandError("claude mcp add", errOut, err))
	}
	return Updated, nil
}

// addArgs is the argument list for `claude mcp add` registering bin with env (KEY=value entries).
func addArgs(bin string, env []string) []string {
	args := []string{"mcp", "add", "-s", "user", serverName}
	for _, kv := range env {
		args = append(args, "-e", kv)
	}
	return append(args, "--", bin, serveArg)
}

// manualAdd is a shell command that adds bin with env (KEY=value entries) in user scope, each value single-quoted.
func manualAdd(bin string, env []string) string {
	cmd := "claude mcp add -s user " + serverName
	for _, kv := range env {
		cmd += " -e " + shellQuote(kv)
	}
	return cmd + " -- " + shellQuote(bin) + " " + serveArg
}

// shellQuote single-quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// commandError describes a failed command, including what it wrote to stderr.
func commandError(what string, stderr []byte, err error) error {
	if msg := strings.TrimSpace(string(stderr)); msg != "" {
		return fmt.Errorf("%s: %s: %w", what, msg, err)
	}
	return fmt.Errorf("%s: %w", what, err)
}

// mcpEntry is what `claude mcp get` reports about a server.
type mcpEntry struct {
	scope, command, args string
	env                  []string
}

// parseMCPGet reads the Scope, Command, Args and Environment lines from `claude mcp get` output.
// The scope is "user", "local" or "project" (the first word of the Scope line, lower-cased).
func parseMCPGet(out []byte) mcpEntry {
	var e mcpEntry
	inEnv := false
	for _, line := range strings.Split(string(out), "\n") {
		indented := strings.HasPrefix(line, "    ")
		line = strings.TrimSpace(line)
		if inEnv && indented && line != "" {
			e.env = append(e.env, line)
			continue
		}
		inEnv = false
		if v, ok := strings.CutPrefix(line, "Scope:"); ok {
			if f := strings.Fields(v); len(f) > 0 {
				e.scope = strings.ToLower(f[0])
			}
		} else if v, ok := strings.CutPrefix(line, "Command:"); ok {
			e.command = strings.TrimSpace(v)
		} else if v, ok := strings.CutPrefix(line, "Args:"); ok {
			e.args = strings.TrimSpace(v)
		} else if line == "Environment:" {
			inEnv = true
		}
	}
	return e
}

// RegisterJSONClient points mcpServers.whatsapp at bin in the JSON config at configPath, as used by
// Claude Desktop and Cursor.
//
// Only the entry's command is set, and args if it has none. Its other keys (env, for example) are
// kept, and so are args that start with "serve". An entry with other args, or a url (a remote
// server), is refused rather than rewritten. Everything else in the file is kept,
// though a rewritten file has its keys sorted and indented by two spaces, and a key that appears
// twice in an object keeps only its last value (as JSON parsers read it anyway).
//
// Before an existing file is first rewritten, it is copied to <file>.bak with the same mode. An existing
// .bak is never replaced, so it keeps the original config. Whenever an existing file is rewritten, the
// .bak's path is returned as backup, so the caller can say where the original is.
// The new file is written to a temporary file and renamed into place. A missing
// file is created with mode 0600, in a 0700 directory if that is missing too; an empty file counts as
// {}. A symlink is followed so the file it points to is updated; a symlink to a missing file is left
// alone. A file that cannot be read as a JSON object (including JSON with comments) is never
// changed, and the error names it.
func RegisterJSONClient(configPath, bin string) (outcome Outcome, backup string, err error) {
	target, existing, mode, err := readConfig(configPath)
	if err != nil {
		return Unchanged, "", err
	}
	root, servers, entry, had, err := decodeConfig(configPath, existing)
	if err != nil {
		return Unchanged, "", err
	}
	changed, err := setEntry(entry, bin)
	if err != nil {
		return Unchanged, "", fmt.Errorf("%s was left unchanged because its mcpServers.whatsapp entry %w", configPath, err)
	}
	if !changed {
		return Unchanged, "", nil
	}
	if servers[serverName], err = encode(entry, ""); err != nil {
		return Unchanged, "", err
	}
	if root["mcpServers"], err = encode(servers, ""); err != nil {
		return Unchanged, "", err
	}
	out, err := encode(root, "  ")
	if err != nil {
		return Unchanged, "", err
	}
	if backup, err = backUp(target, existing, mode); err != nil {
		return Unchanged, "", fmt.Errorf("back up %s: %w", configPath, err)
	}
	if err := writeAtomic(target, append(out, '\n'), mode); err != nil {
		return Unchanged, backup, fmt.Errorf("write %s: %w", configPath, err)
	}
	if had {
		return Updated, backup, nil
	}
	return Added, backup, nil
}

// decodeConfig parses a client config into its top level, its mcpServers object and the whatsapp
// entry (empty, with had false, if there is none). Each must be a JSON object.
func decodeConfig(configPath string, existing []byte) (root, servers, entry map[string]json.RawMessage, had bool, err error) {
	unreadable := func(what string, err error) error {
		return fmt.Errorf("%s was left unchanged because %s could not be read as a JSON object (%v)", configPath, what, err)
	}
	root, servers, entry = map[string]json.RawMessage{}, map[string]json.RawMessage{}, map[string]json.RawMessage{}
	if len(bytes.TrimSpace(existing)) > 0 {
		if root, err = decodeObject(existing); err != nil {
			return nil, nil, nil, false, fmt.Errorf("%w; JSON with comments or trailing commas is not supported, "+
				"so fix or move the file and run setup again", unreadable("it", err))
		}
	}
	if raw, ok := root["mcpServers"]; ok {
		if servers, err = decodeObject(raw); err != nil {
			return nil, nil, nil, false, unreadable("its mcpServers entry", err)
		}
	}
	var raw json.RawMessage
	if raw, had = servers[serverName]; had {
		if entry, err = decodeObject(raw); err != nil {
			return nil, nil, nil, false, unreadable("its mcpServers.whatsapp entry", err)
		}
	}
	return root, servers, entry, had, nil
}

// setEntry points entry at bin and reports whether it changed. args is set to ["serve"] if missing,
// and kept if it starts with "serve". An entry for a remote server (url) or with other args is an
// error, since rewriting it would discard what it was set up to do.
func setEntry(entry map[string]json.RawMessage, bin string) (changed bool, err error) {
	if _, ok := entry["url"]; ok {
		return false, errors.New("is set up as a remote server (it has a url), not a command setup can update")
	}
	var args []any
	if raw, ok := entry["args"]; ok && string(raw) != "null" {
		if json.Unmarshal(raw, &args) != nil {
			return false, fmt.Errorf("has args %s, which must be a list such as [\"serve\"], so setup cannot tell what it runs", raw)
		}
		if len(args) > 0 && args[0] != serveArg {
			return false, fmt.Errorf("has args %s, which do not start with %q, so setup cannot tell what it runs", raw, serveArg)
		}
	}
	if len(args) == 0 {
		entry["args"] = json.RawMessage(`["serve"]`)
		changed = true
	}
	var command string
	if json.Unmarshal(entry["command"], &command) != nil || command != bin {
		entry["command"], _ = json.Marshal(bin) //nolint:errchkjson // marshaling a string cannot fail
		changed = true
	}
	return changed, nil
}

// readConfig resolves configPath through any symlink and reads it. A missing file reads as nil, with
// mode 0600 for when it is created. A symlink whose target is missing is an error.
func readConfig(configPath string) (target string, data []byte, mode os.FileMode, err error) {
	if info, err := os.Lstat(configPath); errors.Is(err, os.ErrNotExist) {
		return configPath, nil, 0o600, nil
	} else if err != nil {
		return "", nil, 0, fmt.Errorf("check %s: %w", configPath, err)
	} else if info.Mode()&os.ModeSymlink != 0 {
		if target, err = filepath.EvalSymlinks(configPath); err != nil {
			dest, _ := os.Readlink(configPath)
			return "", nil, 0, fmt.Errorf("%s is a symlink to %s, which could not be opened (%v), so it was left unchanged; "+
				"create that file or remove the link, then run setup again", configPath, dest, err)
		}
	} else {
		target = configPath
	}
	info, err := os.Stat(target)
	if err != nil {
		return "", nil, 0, fmt.Errorf("stat %s: %w", configPath, err)
	}
	if data, err = os.ReadFile(target); err != nil {
		return "", nil, 0, fmt.Errorf("read %s: %w", configPath, err)
	}
	return target, data, info.Mode().Perm(), nil
}

// backUp copies data, the current contents of target, to target+".bak" with mode, unless that file
// already exists: the first backup holds the config as it was before setup ever changed it. It
// returns the backup's path, whether written now or already there, or "" if target did not exist.
func backUp(target string, data []byte, mode os.FileMode) (string, error) {
	if data == nil {
		return "", nil
	}
	backup := target + ".bak"
	if _, err := os.Lstat(backup); err == nil {
		return backup, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	if err := writeAtomic(backup, data, mode); err != nil {
		return "", err
	}
	return backup, nil
}

// decodeObject decodes data, failing unless it is a JSON object.
func decodeObject(data []byte) (map[string]json.RawMessage, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(data, &m); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			return nil, fmt.Errorf("found %s", typeErr.Value)
		}
		return nil, err
	}
	if m == nil {
		return nil, errors.New("found null")
	}
	return m, nil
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
