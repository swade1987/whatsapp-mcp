#!/usr/bin/env python3
"""Call the whatsapp-mcp server's read tools against invented chats, never the user's.

    python3 .claude/skills/verify/drive.py <tool> ['<json arguments>'] [<tool> ['<json arguments>'] ...]
    python3 .claude/skills/verify/drive.py --list          the tools the server offers, as a client sees them
    python3 .claude/skills/verify/drive.py --setup <dir>   leave the binary, container/ and state/ in <dir>, a new directory

Builds the binary from the working tree and starts `serve` over stdio on a fixture container and an empty
state directory, both temporary. Prints each result as JSON. Exits 1 if any call failed, 2 if it refused to run.

It calls only the tools in READ_TOOLS. The fixture replaces the databases, not the WhatsApp app: a call to
draft_message would open the real app and type into it. Do not add a tool that can reach the app.
"""

import json
import os
import subprocess
import sys
import tempfile

READ_TOOLS = {"list_chats", "read_chat", "search_messages", "find_contact", "draft_status", "list_drafts"}
REPO = os.path.abspath(os.path.join(os.path.dirname(__file__), "../../.."))


def parse(args):
    calls = []
    for arg in args:
        if arg.lstrip().startswith("{"):
            if not calls:
                sys.exit("drive.py: arguments given before a tool name")
            calls[-1][1] = json.loads(arg)
        else:
            calls.append([arg, {}])
    refused = sorted({name for name, _ in calls} - READ_TOOLS)
    if refused:
        print(f"drive.py: refused {', '.join(refused)}: only {', '.join(sorted(READ_TOOLS))} are safe here", file=sys.stderr)
        sys.exit(2)
    return calls


def set_up(tmp):
    """Put the binary, the fixture container and an empty state directory in tmp, and return their paths."""
    binary, box, state = (os.path.join(tmp, n) for n in ("whatsapp-mcp", "container", "state"))
    os.mkdir(state)
    subprocess.run(["go", "build", "-o", binary, "."], cwd=REPO, check=True)
    subprocess.run(
        ["go", "test", "-count=1", "-run", "^TestExportFixture$", "./pkg/store/storetest"],
        cwd=REPO, check=True, stdout=subprocess.DEVNULL, env={**os.environ, "WAMCP_FIXTURE_OUT": box},
    )
    if not os.path.exists(os.path.join(box, "ChatStorage.sqlite")):
        sys.exit("drive.py: the fixture was not written")
    return binary, box, state


def main():
    if len(sys.argv) < 2 or sys.argv[1] in ("-h", "--help"):
        print(__doc__)
        sys.exit(2)
    if sys.argv[1] == "--setup":
        if len(sys.argv) != 3:
            sys.exit("drive.py: --setup takes one directory")
        os.makedirs(sys.argv[2])
        print("\n".join(set_up(os.path.abspath(sys.argv[2]))))
        return
    listing = sys.argv[1] == "--list"
    calls = [] if listing else parse(sys.argv[1:])

    with tempfile.TemporaryDirectory() as tmp:
        binary, box, state = set_up(tmp)
        server = subprocess.Popen(
            [binary, "serve", "--container-dir", box, "--state-dir", state],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, text=True,
        )

        def send(message):
            server.stdin.write(json.dumps({"jsonrpc": "2.0", **message}) + "\n")
            server.stdin.flush()

        def request(number, method, params):
            send({"id": number, "method": method, "params": params})
            for line in server.stdout:
                reply = json.loads(line)
                if reply.get("id") == number:
                    return reply
            sys.exit(f"drive.py: the server stopped before answering {method}")

        failed = False
        try:
            request(0, "initialize", {"protocolVersion": "2025-06-18", "capabilities": {},
                                      "clientInfo": {"name": "verify", "version": "0"}})
            send({"method": "notifications/initialized"})
            if listing:
                print(json.dumps(request(1, "tools/list", {}), indent=2))
            for number, (name, arguments) in enumerate(calls, start=1):
                reply = request(number, "tools/call", {"name": name, "arguments": arguments})
                result = reply.get("result", {})
                failed = failed or "error" in reply or bool(result.get("isError"))
                shown = result.get("structuredContent") or reply.get("error") or result
                print(f"--- {name} {json.dumps(arguments)}{' FAILED' if 'error' in reply or result.get('isError') else ''}")
                print(json.dumps(shown, indent=2, ensure_ascii=False))
        finally:
            server.stdin.close()
            server.wait(timeout=20)
    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
