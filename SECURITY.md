Security policy
===============

whatsapp-mcp reads your private messages and can place text in WhatsApp's message box, so a security bug here can expose or misuse what is in your chats. Reports are welcome and taken seriously.

Supported versions
------------------

Security fixes go into the latest minor release of 1.x. Fixes are not backported to older minor releases, so upgrade to the latest release to get them.

| Version | Supported |
|---|---|
| Latest 1.x minor release | Yes |
| Older 1.x minor releases | No |
| Anything before 1.0.0 | No |

Reporting a vulnerability
-------------------------

Report vulnerabilities privately through GitHub's private vulnerability reporting: open the repository's **Security** tab and choose **Report a vulnerability**, or go straight to <https://github.com/swade1987/whatsapp-mcp/security/advisories/new>.

Never report a vulnerability in a public issue, pull request or discussion. A public report tells attackers about the problem before users have a fix.

A useful report includes:

- the whatsapp-mcp version (`whatsapp-mcp --version`), your macOS version and your MCP client
- what an attacker can do, and what they need first (for example, a message sent to you, or code already running on your Mac)
- steps to reproduce, or a proof of concept

Leave real message content, contact names and phone numbers out of the report. Made-up values are enough to show the problem.

What happens next
-----------------

These are targets, not guarantees.

- Acknowledgement of your report within 3 business days.
- An initial assessment within 10 business days, saying whether the report is accepted as a vulnerability, how severe it is, and the planned next step.

Accepted reports are fixed in a new release and disclosed through a GitHub security advisory once the fix is available. You are credited in the advisory unless you ask not to be.

Scope
-----

In scope is anything in this repository that could:

- send a WhatsApp message (whatsapp-mcp must never send)
- place a draft in a chat other than the one requested
- write to WhatsApp's database, which whatsapp-mcp opens read-only
- leak message content, transcripts or the backup off your Mac
- let the text of a message instruct the AI assistant using whatsapp-mcp (prompt injection), for example by getting the assistant to read other chats or to draft text the user did not ask for

Out of scope:

- vulnerabilities in WhatsApp, macOS, your MCP client or the AI model itself; report those to their vendors
- attacks that already need full control of your user account on the Mac, since such an attacker can read WhatsApp's data directly
- the documented behaviour in [docs/limitations.md](docs/limitations.md), unless you can show it is exploitable

[docs/safety.md](docs/safety.md) describes the protections whatsapp-mcp is meant to provide. A way around any of them is in scope.

Verifying releases
------------------

Release archives are signed, and come with checksums, build provenance attestations and SBOMs. [docs/verifying-releases.md](docs/verifying-releases.md) shows how to check that a download was built by this repository's release workflow and has not been altered.
