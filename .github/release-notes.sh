#!/usr/bin/env bash
# Writes the CHANGELOG.md entry of a version to a file, for use as the release notes: release-notes.sh v0.5.0 RELEASE_NOTES.md
# Fails when the version has no entry, so no release goes out without a changelog.
set -euo pipefail
tag="${1:?usage: release-notes.sh vX.Y.Z outfile}"
out="${2:?usage: release-notes.sh vX.Y.Z outfile}"
version="${tag#v}"
awk -v v="$version" '
  /^## / { if (found) exit; if ($2 == v) { found = 1; next } }
  found { print }
' CHANGELOG.md | sed -e '/./,$!d' > "$out"
if [ ! -s "$out" ]; then
  echo "CHANGELOG.md has no entry '## $version - <date>' (or it is empty): write it before tagging." >&2
  exit 1
fi
{ echo; echo "Full history: [CHANGELOG.md](https://github.com/elmerisllc/terraform-provider-algizian/blob/main/CHANGELOG.md)"; } >> "$out"
