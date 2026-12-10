whatsapp-mcp
============

[![ci](https://github.com/swade1987/whatsapp-mcp/actions/workflows/ci.yml/badge.svg?branch=main)](https://github.com/swade1987/whatsapp-mcp/actions/workflows/ci.yml)
[![OpenSSF Scorecard](https://api.securityscorecards.dev/projects/github.com/swade1987/whatsapp-mcp/badge)](https://scorecard.dev/viewer/?uri=github.com/swade1987/whatsapp-mcp)
[![Latest release](https://img.shields.io/github/v/release/swade1987/whatsapp-mcp)](https://github.com/swade1987/whatsapp-mcp/releases/latest)
[![Licence: MIT](https://img.shields.io/github/license/swade1987/whatsapp-mcp)](LICENSE)

whatsapp-mcp is an [MCP](https://modelcontextprotocol.io) server for macOS that lets your AI assistant work with your WhatsApp chats. It reads the database the WhatsApp app for Mac keeps on your Mac, read-only, so your assistant can list your chats, read them, search your messages and find contacts. Voice notes are transcribed on your Mac with whisper.cpp. When you want a reply, your assistant can place a draft in the chat's message box, and you read it and press send yourself. whatsapp-mcp never sends a message.

whatsapp-mcp is an independent project. It is not affiliated with, endorsed by, or sponsored by WhatsApp or Meta.

It runs on macOS 13 Ventura or later. Windows: planned, being evaluated. Linux: not currently possible without an unofficial WhatsApp client.

```mermaid
flowchart LR
    client["Your AI assistant<br/>(MCP client)"] <--> server["whatsapp-mcp"]
    server -- "reads, read-only" --> db[("WhatsApp's database<br/>on your Mac")]
    server -- "transcribes voice notes locally" --> whisper["ffmpeg and whisper.cpp"]
    server -- "places a draft, never sends" --> app["WhatsApp app for Mac"]
```

Quick start
-----------

You need a Mac with the WhatsApp app installed and signed in, an MCP client such as Claude Code, Claude Desktop or Cursor, and [Homebrew](https://brew.sh).

```console
brew install swade1987/tap/whatsapp-mcp
whatsapp-mcp setup
```

Setup downloads the speech recognition model (about 1.6 GB), registers whatsapp-mcp with the MCP clients it finds, and installs an hourly backup of your chats. It ends by listing what is left for you to do: grant Full Disk Access and Accessibility to the app that runs your MCP client, then restart that app. The [installation guide](docs/installation.md) walks through each step.

Safety
------

Your assistant can read your chats, but it cannot send anything: no code path in whatsapp-mcp presses send, and a test scans the source for anything that could. Drafting refuses whenever it cannot be sure the text lands in the right, empty message box. Apart from downloading the model during setup, whatsapp-mcp makes no network connections. Message text comes from anyone who can message you, so whatsapp-mcp tells your assistant to treat it as untrusted. If you want to know more about these guarantees and the code that keeps them, read the [safety model](docs/safety.md).

Documentation
-------------

- If you want to know more about installing, upgrading or uninstalling, read the [installation guide](docs/installation.md).
- If you want to know more about connecting MCP clients and the macOS permissions, read the [configuration guide](docs/configuration.md).
- If you want to know more about what whatsapp-mcp will and will not do, read the [safety model](docs/safety.md).
- If you want to know more about how the pieces fit together, read the [architecture overview](docs/architecture.md).
- If you want to know more about why it is built this way, read the [design decisions](docs/design.md).
- If you want to know more about what it cannot do, read the [limitations](docs/limitations.md).
- If you want to know more about common questions, read the [FAQ](docs/faq.md).
- If you want to know more about fixing an error, read the [troubleshooting guide](docs/troubleshooting.md).
- If you want to know more about the hourly backup of your chats, read the [backup guide](docs/backup.md).
- If you want to know more about checking that a release was built from this repository, read the [release verification guide](docs/verifying-releases.md).
- If you want to know more about where the project may go next, read the [roadmap](docs/roadmap.md).
- If you want to know more about getting help, read the [support guide](SUPPORT.md).

Contributing, security and licence
----------------------------------

If you want to know more about contributing, read the [contributing guide](CONTRIBUTING.md). Everyone taking part follows the [code of conduct](CODE_OF_CONDUCT.md).

If you want to know more about reporting a vulnerability, read the [security policy](SECURITY.md). Please do not report security problems in public issues.

whatsapp-mcp is released under the [MIT licence](LICENSE).
