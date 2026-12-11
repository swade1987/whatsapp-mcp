#!/usr/bin/env bash
# Reads the files a pull request changes, one per line, and prints true when every one of them is
# documentation that no Go check depends on, or false otherwise. The changes workflow uses it to let
# the Go checks skip on a pull request that only changes documentation.
#
# Documentation is matched by what a file is, never by the directory it sits in, because the Go
# toolchain builds a .go or .c file wherever it is (pkg/draft/bindings_test.go uses docs/zz as its
# example of code outside pkg/). Markdown in a testdata directory, or beside Go files anywhere but
# the repository root, counts as code, as that Go code can embed or read it.
#
# A page named anywhere in the Go code counts as code too: pkg/commands/setup/docs_test.go reads
# docs/installation.md, so an edit to that page can fail the test job. Name such a page by its
# repository path (docs/installation.md), as that is what this script searches for.
#
# Run it from the root of a checkout, as it searches the Go code with git grep.
set -euo pipefail

any=false
while IFS= read -r file; do
  [ -n "$file" ] || continue
  any=true
  case "$file" in
    testdata/* | */testdata/*)
      echo false
      exit 0
      ;;
    *.md | zensical.toml | .lychee.toml | .github/requirements/docs.in | .github/requirements/docs.txt | \
      .github/scripts/docs-index.py | .github/workflows/docs.yml | .github/workflows/lychee.yml | \
      .github/ISSUE_TEMPLATE/*.yml) ;;
    *)
      echo false
      exit 0
      ;;
  esac
  dir=$(dirname "$file")
  if [ "$dir" != . ] && [ -n "$(git ls-files -- ":(glob)$dir/*.go")" ]; then
    echo false
    exit 0
  fi
  if git grep -q -F -e "$file" -- '*.go'; then
    echo false
    exit 0
  fi
done
echo "$any"
