Purpose
=======

Gives a coding agent a safe way to run the real server and see a change work, instead of stopping at the unit tests. Claude Code runs a project skill named `verify` before each commit, except for changes to docs or tests (https://code.claude.com/docs/en/skills, "Run your checks before each commit", read 2026-12-28).

Provenance
==========

- **2026-12-28**: created, with `drive.py` and `pkg/store/storetest/export_test.go`.

Design decisions
================

- **Only read tools, by an allowlist in the script.** `serve` on a fixture still drives the real WhatsApp app when a draft tool is called, because only the databases are swapped. An allowlist also refuses a tool added later until someone decides it is safe.
- **The fixture comes from `storetest`**, exported by a test that does nothing unless `WAMCP_FIXTURE_OUT` is set, so there is one set of invented chats and not a second copy.
- **Stdio, not HTTP.** The HTTP server adds a token and a port and answers through the same tools. A change to `pkg/commands/serve/http.go` needs `serve --http` on the `--setup` directory instead.
