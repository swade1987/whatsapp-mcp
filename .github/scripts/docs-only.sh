#!/usr/bin/env bash
# Reads the files a pull request changes, one per line, and prints true when every one of them is
# documentation that no Go check depends on, or false otherwise. The changes workflow uses it to let
# the Go checks skip on a pull request that only changes documentation.
#
# A page named in a Go test counts as code: pkg/commands/setup/docs_test.go reads
# docs/installation.md, so an edit to that page can fail the test job.
#
# Run it from the root of a checkout, as it searches the Go tests with git grep.
set -euo pipefail

any=false
while IFS= read -r file; do
  [ -n "$file" ] || continue
  any=true
  case "$file" in
    *.md | docs/* | zensical.toml | .lychee.toml | .github/requirements/docs.* | \
      .github/scripts/docs-index.py | .github/workflows/docs.yml | .github/workflows/lychee.yml | \
      .github/ISSUE_TEMPLATE/*) ;;
    *)
      echo false
      exit 0
      ;;
  esac
  if git grep -q -F -e "$file" -- '*_test.go'; then
    echo false
    exit 0
  fi
done
echo "$any"
