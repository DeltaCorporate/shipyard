#!/usr/bin/env bash
# Print the section of CHANGELOG.md for a version, such as v0.1.0. Fails without one.
set -euo pipefail
version="${1:-}"
if ! [[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+$ ]]; then
  echo "\"$version\" is not a version such as v1.2.3" >&2
  exit 1
fi
notes="$(awk -v title="## $version" '/^## /{found = ($0 == title); next} found' "$(dirname "$0")/../CHANGELOG.md")"
if [ -z "${notes//[[:space:]]/}" ]; then
  echo "CHANGELOG.md has no section \"## $version\"" >&2
  exit 1
fi
echo "$notes"
