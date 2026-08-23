#!/usr/bin/env bash
#
# Fetch the official Lua test suite for a given version and apply the
# go-lua workaround patch, if one exists for that version or its
# major.minor line.
#
# Usage: scripts/fetch-lua-tests.sh [version] [--force]
#
# Suites are extracted to testdata/lua-tests/<version>/, which is gitignored.
# Point the Go tests at a version with LUA_TESTS_VERSION=<version> go test ./...

set -euo pipefail

DEFAULT_VERSION=5.2.2
BASE_URL=https://www.lua.org/tests

version=$DEFAULT_VERSION
force=0
for arg in "$@"; do
  case $arg in
    --force) force=1 ;;
    -h|--help) sed -n '2,11p' "$0" | sed 's/^# \?//'; exit 0 ;;
    -*) echo "unknown flag: $arg" >&2; exit 2 ;;
    *) version=$arg ;;
  esac
done

root=$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)
dest=$root/testdata/lua-tests/$version
checksums=$root/testdata/lua-tests.sha256

# Prefer a patch pinned to the exact version, falling back to one covering the
# whole major.minor line, since the suite rarely changes within one.
patch_file=$root/testdata/patches/$version.patch
if [[ ! -f $patch_file ]]; then
  patch_file=$root/testdata/patches/${version%.*}.patch
fi
tarball=lua-$version-tests.tar.gz

if [[ -d $dest && $force -eq 0 ]]; then
  echo "Lua $version test suite already present in ${dest#"$root"/}. Re-fetch with --force."
  exit 0
fi

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

echo "Downloading $BASE_URL/$tarball"
curl -sSfL -o "$work/$tarball" "$BASE_URL/$tarball"

expected=$(awk -v f="$tarball" '$2 == f { print $1 }' "$checksums")
actual=$(shasum -a 256 "$work/$tarball" | awk '{ print $1 }')
if [[ -z $expected ]]; then
  echo "Warning: $tarball is not pinned. Add this line to ${checksums#"$root"/} to pin it:" >&2
  echo "  $actual  $tarball" >&2
elif [[ $expected != "$actual" ]]; then
  echo "Checksum mismatch for $tarball: expected $expected, got $actual" >&2
  exit 1
fi

tar xzf "$work/$tarball" -C "$work"
extracted=$work/lua-$version-tests
if [[ ! -d $extracted ]]; then
  echo "Unexpected archive layout: $extracted not found" >&2
  exit 1
fi

# The archive ships read-only files; tests and patches both need to write here.
chmod -R u+w "$extracted"

if [[ -f $patch_file ]]; then
  echo "Applying ${patch_file#"$root"/}"
  patch -p1 -s -d "$extracted" < "$patch_file"
else
  echo "Warning: no patch for Lua $version; running the suite unmodified." >&2
fi

rm -rf "$dest"
mkdir -p "$(dirname "$dest")"
mv "$extracted" "$dest"
echo "Lua $version test suite ready in ${dest#"$root"/}"
