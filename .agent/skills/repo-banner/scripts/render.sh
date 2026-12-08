#!/bin/sh
# Runs render.cjs with the packages it needs:
#
#   render.sh [--repo <dir>] [--html <dir>] [<banner name> ...]
#
# It starts npx from a neutral directory, because a repository that pins another package
# manager through devEngines refuses to run npx inside it.
set -e

here="$(cd "$(dirname "$0")" && pwd)"
BANNER_REPO="$(git rev-parse --show-toplevel 2>/dev/null || true)"
export BANNER_REPO

cd "${TMPDIR:-/tmp}"
exec npx -y \
  -p playwright@1.60.0 \
  -p @fontsource/plus-jakarta-sans@5.3.1 \
  -p @fontsource/inter@5.3.1 \
  -p @fontsource/jetbrains-mono@5.3.1 \
  sh -c 'script="$1"; shift; NODE_PATH="$(dirname "$(command -v playwright)")/.." exec node "$script" "$@"' \
  sh "$here/render.cjs" "$@"
