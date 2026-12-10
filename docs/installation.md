Installation
============

This page takes you from nothing to an AI assistant that can read your WhatsApp chats. Most people need only the first five sections. Building from source and the release archives are covered at the end, followed by how to uninstall.

What you need
-------------

- **A Mac with Apple silicon or Intel, running macOS 13 Ventura or later.** whatsapp-mcp runs only on macOS. Windows: planned, being evaluated. Linux: not currently possible without an unofficial WhatsApp client. See [limitations.md](limitations.md#macos-only).
- **The WhatsApp app for Mac**, installed, opened and signed in on the same Mac user account, with your chats loaded. whatsapp-mcp reads the database that app keeps on your Mac, so WhatsApp Web and other WhatsApp clients do not work ([limitations.md](limitations.md#only-the-whatsapp-app-for-mac-not-whatsapp-web)).
- **An MCP client**: an AI assistant app that can use MCP servers. Setup configures Claude Code, Claude Desktop and Cursor for you; [configuration.md](configuration.md#other-mcp-clients) covers others.
- **[Homebrew](https://brew.sh)**, to install whatsapp-mcp and the tools it uses to transcribe voice notes. Homebrew fully supports only Apple silicon Macs running macOS 15 Sequoia or later. On macOS 13 or 14, or on an Intel Mac, Homebrew calls your Mac unsupported: it may still work, but it may have to build `ffmpeg` and `whisper.cpp` from source, which takes much longer. See Homebrew's [support tiers](https://docs.brew.sh/Support-Tiers).
- **About 1.6 GB of free disk space** for the speech recognition model that transcribes voice notes. You can skip it if you do not need voice notes transcribed.

Install with Homebrew
---------------------

```console
brew install swade1987/tap/whatsapp-mcp
```

Homebrew builds whatsapp-mcp from source on your Mac, so macOS does not block it as a download from the internet. It also installs `ffmpeg` and `whisper.cpp`, which transcribe voice notes on your Mac, and the backup launcher that the hourly backup runs.

Run setup
---------

Run setup as yourself, not with `sudo`:

```console
whatsapp-mcp setup
```

It runs three steps and prints what each one did:

1. **Transcription model.** Downloads the Whisper model (about 1.6 GB) and checks it. This takes a while on a slow connection. Press Ctrl-C to stop; nothing half-downloaded is left behind, and running setup again starts the download over.
2. **MCP clients.** Registers whatsapp-mcp with each of Claude Code, Claude Desktop and Cursor that it finds on your Mac, and says which it skipped and why.
3. **Hourly backup.** Installs a job that copies your chats into a private backup on your Mac every hour. See [backup.md](backup.md).

It ends with a **What to do next** section. When there is something left for you to do, this is a numbered list of the permissions to grant and the apps to restart, named for the clients it set up. Keep it open for the next step.

To leave out a step, add `--skip-model`, `--skip-clients` or `--skip-backup`. To set up only some clients, add `--client` once for each: `claude-code`, `claude-desktop` or `cursor`. [configuration.md](configuration.md#what-setup-configures) lists every option and shows exactly what setup changes in each client's configuration.

Running setup again is safe: it changes nothing that is already set up and does not download the model again, though it does reload the hourly backup job. Rerun it after fixing a failed step, installing another client, or upgrading.

Grant the macOS permissions
---------------------------

whatsapp-mcp needs two permissions, and macOS gives them to the app that runs your MCP client, not to whatsapp-mcp:

| You use | Grant the permissions to |
|---|---|
| Claude Code | The terminal app you run `claude` in, such as Terminal, iTerm2 or Ghostty. If you run `claude` in an editor's built-in terminal, such as VS Code's or Cursor's, grant the editor. |
| Claude Desktop | Claude |
| Cursor | Cursor |

Grant that app both of these:

1. Open System Settings > Privacy & Security > **Full Disk Access**. If the app is listed, turn its switch on. Otherwise click **+**, choose the app (Terminal is in Applications > Utilities), click **Open**, and make sure its switch is on. This lets whatsapp-mcp read WhatsApp's database.
2. Do the same in System Settings > Privacy & Security > **Accessibility**. This lets whatsapp-mcp place a draft in WhatsApp's message box.
3. Quit the app completely and open it again. For Claude Desktop that means Claude > Quit Claude, not just closing the window. For Claude Code, quit and reopen the terminal, then start a new `claude` session.

If setup installed the backup job, also give its launcher Full Disk Access, as the list from setup describes. The launcher is in a hidden folder, so in the file dialog press **Command-Shift-G**, paste this path and choose **Open**:

```text
~/Library/Application Support/whatsapp-mcp/whatsapp-mcp-backup
```

Until you do, every hourly backup fails. [backup.md](backup.md#granting-full-disk-access-to-the-launcher) has the details, and [configuration.md](configuration.md#macos-permissions) explains why each permission goes where it does.

Check that it works
-------------------

Make sure WhatsApp is open, then ask your assistant:

```text
List my most recent WhatsApp chats.
```

It should call the `list_chats` tool and show your chats. If your client asks whether to allow the tool, allow it.

If it does not work:

- **The assistant has no WhatsApp tools.** The client has not loaded the server. Check that you restarted the client after setup. In Claude Code, the `/mcp` command shows whether `whatsapp` is connected; `claude mcp get whatsapp` shows how it is registered.
- **The server fails to start, or the error mentions "operation not permitted".** The app that runs your client is missing Full Disk Access, or was not restarted after you granted it.
- **Anything else.** [troubleshooting.md](troubleshooting.md) lists each error and its fix.

Drafting needs a WhatsApp window open, and it refuses when you were using WhatsApp in the last few minutes, so test it when you are not typing in WhatsApp. [safety.md](safety.md) explains what drafting can and cannot do. It never sends a message.

Upgrading
---------

With Homebrew:

```console
brew upgrade whatsapp-mcp
```

Your clients and the backup job run whatsapp-mcp through Homebrew's `bin` path, which stays the same across upgrades, so nothing needs reconfiguring and the backup launcher keeps its Full Disk Access grant. Restart your MCP client (or start a new Claude Code session) to run the new version.

Install from source
-------------------

Build from source if you want to change whatsapp-mcp or run it before a release. You need:

- Go 1.27.5 or later (`brew install go`).
- Apple's Command Line Tools (`xcode-select --install`). whatsapp-mcp uses C code for the Accessibility API, so it needs a C compiler.
- `ffmpeg` and `whisper.cpp`, to transcribe voice notes: `brew install ffmpeg whisper.cpp`.

Clone the repository and install:

```console
git clone https://github.com/swade1987/whatsapp-mcp.git
cd whatsapp-mcp
make setup
```

`make setup` runs `make install` and then `whatsapp-mcp setup`. `make install` builds `whatsapp-mcp` and the backup launcher, `whatsapp-mcp-backup`, into your Go bin directory (`$(go env GOBIN)`, or `$(go env GOPATH)/bin` if `GOBIN` is not set). Setup then does the same three steps as above, with your clients pointing at the binary in that directory. Grant the permissions and check that it works as described above.

`make setup` runs whatsapp-mcp by its full path, so it works even if the Go bin directory is not on your `PATH`. To type `whatsapp-mcp` on its own later, for example to rerun setup, add that directory to your `PATH`. With zsh, the default shell on macOS:

```console
echo "export PATH=\"$(go env GOPATH)/bin:\$PATH\"" >> ~/.zshrc
```

Then open a new terminal window. If you set `GOBIN`, add that directory instead.

To upgrade, pull and reinstall:

```console
git pull
make install
```

The backup launcher setup copied into the state directory is never replaced by a reinstall, so it keeps its Full Disk Access grant. It runs `whatsapp-mcp` from your Go bin directory, so if you later switch to Homebrew, see [backup.md](backup.md#the-launcher-and-full-disk-access) to point it at the new path.

Release archives
----------------

Each [release](https://github.com/swade1987/whatsapp-mcp/releases) also has a signed archive for Apple silicon (`darwin-arm64`) and Intel (`darwin-amd64`). The archives are for people who are comfortable checking a download's signature and clearing macOS's quarantine flag themselves. If that is not you, use Homebrew.

An archive holds only the `whatsapp-mcp` server. It has no backup launcher, so setup skips the hourly backup and says why, and it does not include `ffmpeg` or `whisper.cpp` (`brew install ffmpeg whisper.cpp`).

The binary is not notarized by Apple (the [FAQ](faq.md#why-isnt-the-binary-notarized) explains why), so if macOS has quarantined it, Gatekeeper blocks it the first time it runs. To use an archive:

1. Check it as described in [verifying-releases.md](verifying-releases.md), and go on only if every check passes.
2. Extract it and put `whatsapp-mcp` where it will stay, in a directory on your `PATH`.
3. See whether macOS quarantined it. If `xattr <path>/whatsapp-mcp` lists `com.apple.quarantine`, remove the flag:

   ```console
   xattr -d com.apple.quarantine <path>/whatsapp-mcp
   ```

   Only do this for a binary that passed step 1. The flag is what makes macOS ask before running an unknown download.

4. Run `whatsapp-mcp setup`. Setup points your clients at the path you ran it from, so if you move the binary later, run setup again.

Uninstall
---------

Remove the pieces in this order. Each step undoes one thing setup or the install did, so you can also stop after any of them.

1. **Remove whatsapp-mcp from your MCP clients.**

   - Claude Code:

     ```console
     claude mcp remove whatsapp -s user
     ```

   - Claude Desktop: delete the `whatsapp` entry under `mcpServers` in `~/Library/Application Support/Claude/claude_desktop_config.json`, then quit and reopen Claude.
   - Cursor: delete the `whatsapp` entry under `mcpServers` in `~/.cursor/mcp.json`, then quit and reopen Cursor.

   Setup saved each JSON file as it was before its first change, with `.bak` added to the name. You can restore that copy instead, but it also undoes any change you made to the file since, so editing out the entry is usually safer. Delete the `.bak` file when you no longer need it.

2. **Stop and remove the hourly backup job.**

   ```console
   launchctl bootout gui/$(id -u)/com.swade1987.whatsapp-mcp.backup
   rm ~/Library/LaunchAgents/com.swade1987.whatsapp-mcp.backup.plist
   ```

   If the job is not loaded, `launchctl bootout` reports an error; that is fine.

3. **Delete whatsapp-mcp's state directory.** It holds your backup, the voice note transcripts, the model, the backup log and the backup launcher.

   Before you run this, know that it deletes your WhatsApp backup and every transcript, and cannot be undone. To keep the backup, first copy `backup.sqlite` somewhere private, as described in [backup.md](backup.md#what-the-backup-is-for).

   ```console
   rm -rf ~/Library/Application\ Support/whatsapp-mcp
   ```

4. **Remove the program.**

   - Homebrew:

     ```console
     brew uninstall whatsapp-mcp
     ```

     This leaves `ffmpeg` and `whisper.cpp` installed. Remove them with `brew uninstall` too if nothing else on your Mac uses them.

   - From source:

     ```console
     rm "$(go env GOPATH)/bin/whatsapp-mcp" "$(go env GOPATH)/bin/whatsapp-mcp-backup"
     ```

     If you set `GOBIN`, remove the two files from that directory instead.

   - From a release archive: delete the `whatsapp-mcp` file you put on your `PATH`.

5. **Revoke the permissions.** In System Settings > Privacy & Security > Full Disk Access, select `whatsapp-mcp-backup` and click **−**. The entry can stay in the list after the launcher file is gone, so remove it even though step 3 deleted the file. Then, only for apps you granted access just for whatsapp-mcp, remove them from Full Disk Access and Accessibility in the same way. Your terminal or another tool may still need them.
