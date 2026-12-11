#!/usr/bin/env python3
"""Write docs/index.md, the documentation site's home page, from README.md.

README.md is the only source of the home page's text. Its links are written for GitHub, relative to
the repository root, so this rewrites them for the site:

- docs/installation.md#uninstall becomes installation.md#uninstall, a page of the site.
- Any other file in the repository, such as LICENSE or CONTRIBUTING.md, becomes its GitHub URL on
  main, because the site holds only the pages under docs/.
- Links to websites and to headings on the same page are left alone.

It rewrites inline links and images, [text](target "title"), and reference definitions,
[name]: target. Text inside code spans and fenced code blocks is left as it is. A link to a file
that does not exist stops the build.

docs/index.md is generated, so it is ignored by git: edit README.md instead. The docs workflow and
`make docs` run this before building the site.
"""

import re
import sys
from pathlib import Path

REPO_URL = "https://github.com/swade1987/whatsapp-mcp"
ROOT = Path(__file__).resolve().parents[2]

# The target of an inline link or image, optionally in angle brackets and followed by a title.
INLINE = re.compile(r"(\]\(\s*)(<[^>]*>|[^)\s]+)")
# A reference definition: [name]: target
REFERENCE = re.compile(r"^(\s{0,3}\[[^\]]+\]:\s*)(<[^>]*>|\S+)")
# Code spans, which are left alone.
CODE_SPAN = re.compile(r"(`+).*?\1")


def rewrite(target: str) -> str:
    bracketed = target.startswith("<") and target.endswith(">")
    if bracketed:
        target = target[1:-1]
    if re.match(r"^[a-z][a-z0-9+.-]*:", target) or target.startswith("#"):
        new = target
    else:
        while target.startswith("./"):
            target = target[2:]
        path = target.split("#", 1)[0]
        if not (ROOT / path).exists():
            sys.exit(f"README.md links to {target}, which does not exist")
        if target.startswith("docs/"):
            new = target[len("docs/") :]
        else:
            new = f"{REPO_URL}/blob/main/{target}"
    return f"<{new}>" if bracketed else new


def rewrite_line(line: str) -> str:
    line = REFERENCE.sub(lambda m: m.group(1) + rewrite(m.group(2)), line)
    # Rewrite only the text between code spans.
    parts, last = [], 0
    for span in CODE_SPAN.finditer(line):
        parts.append(INLINE.sub(lambda m: m.group(1) + rewrite(m.group(2)), line[last : span.start()]))
        parts.append(span.group(0))
        last = span.end()
    parts.append(INLINE.sub(lambda m: m.group(1) + rewrite(m.group(2)), line[last:]))
    return "".join(parts)


def main() -> None:
    lines, fence = [], None
    for line in (ROOT / "README.md").read_text(encoding="utf-8").split("\n"):
        marker = re.match(r"^\s*(`{3,}|~{3,})", line)
        if fence is None and marker:
            fence = marker.group(1)
        elif fence is not None and line.strip().startswith(fence):
            fence = None
        elif fence is None:
            line = rewrite_line(line)
        lines.append(line)
    header = "<!-- Generated from README.md by .github/scripts/docs-index.py. Edit README.md instead. -->\n\n"
    (ROOT / "docs" / "index.md").write_text(header + "\n".join(lines), encoding="utf-8")


if __name__ == "__main__":
    main()
