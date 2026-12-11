#!/usr/bin/env python3
"""Write docs/index.md, the documentation site's home page, from README.md.

README.md is the only source of the home page's text. Its links are written for GitHub, relative to
the repository root, so this rewrites them for the site:

- docs/installation.md#uninstall becomes installation.md#uninstall, a page of the site.
- Any other file in the repository, such as LICENSE or CONTRIBUTING.md, becomes its GitHub URL on
  main, because the site holds only the pages under docs/.
- Links to websites and to headings on the same page are left alone.

docs/index.md is generated, so it is ignored by git: edit README.md instead. The docs workflow and
`make docs` run this before building the site.
"""

import re
import sys
from pathlib import Path

REPO_URL = "https://github.com/swade1987/whatsapp-mcp"
ROOT = Path(__file__).resolve().parents[2]

# The target of an inline Markdown link or image: the part in brackets after ](.
LINK = re.compile(r"\]\(([^)\s]+)\)")


def rewrite(target: str) -> str:
    if re.match(r"^[a-z][a-z0-9+.-]*:", target) or target.startswith("#"):
        return target
    if target.startswith("docs/"):
        return target[len("docs/") :]
    path = target.split("#", 1)[0]
    if not (ROOT / path).exists():
        sys.exit(f"README.md links to {target}, which does not exist")
    return f"{REPO_URL}/blob/main/{target}"


def main() -> None:
    readme = (ROOT / "README.md").read_text(encoding="utf-8")
    page = LINK.sub(lambda m: f"]({rewrite(m.group(1))})", readme)
    header = "<!-- Generated from README.md by .github/scripts/docs-index.py. Edit README.md instead. -->\n\n"
    (ROOT / "docs" / "index.md").write_text(header + page, encoding="utf-8")


if __name__ == "__main__":
    main()
