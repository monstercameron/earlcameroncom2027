#!/bin/sh
# ec-autoupdate.sh — deploy earlcameron.com's newest v* release tag when it changes.
#
# Driven two ways on the droplet:
#   - Primary: the deploy webhook (POST /internal/deploy-hook) fired by GitHub
#     Actions right after ghcr.io/monstercameron/earlcameroncom2027:vX.Y.Z is pushed.
#   - Fallback: daily ec-autoupdate.timer in case a webhook delivery is missed.
#
# The webhook carries NO tag and NO command — only a shared secret proving the
# request came from Actions. Everything about WHICH version to run is decided
# here on the box from git tags and the published GHCR manifest. `latest` and
# `sha-` tags are ignored on purpose: production pins immutable vX.Y.Z tags.
#
# Idempotent and safe to run by hand: `sh /usr/local/bin/ec-autoupdate.sh`.
set -eu

SRC="${EC_SRC_DIR:-/opt/earlcameron2027/src}"
APP="${EC_APP_DIR:-/opt/earlcameron2027}"
IMAGE="ghcr.io/monstercameron/earlcameroncom2027"

log() { printf '[ec-autoupdate] %s\n' "$1"; }

[ -d "$SRC/.git" ] || { log "ERROR: $SRC is not a git checkout"; exit 1; }
[ -f "$APP/compose.yaml" ] || { log "ERROR: $APP/compose.yaml missing"; exit 1; }

# Freshen tags and the mirror checkout first so deploy scripts evolve with the
# release. --force and --prune-tags ensure a moved tag never wedges future runs.
git -C "$SRC" fetch --tags --force --prune-tags --quiet origin
git -C "$SRC" reset -q --hard origin/main

latest=$(git -C "$SRC" tag -l 'v[0-9]*' --sort=-v:refname | head -n1)
if [ -z "$latest" ]; then
    log "no v* tags exist yet — nothing to deploy"
    exit 0
fi

current=$(grep -oE 'earlcameroncom2027:[^[:space:]]+' "$APP/compose.yaml" | head -n1 | sed 's/^.*://; s/}$//' || true)
if [ "$current" = "$latest" ]; then
    log "up to date ($current)"
    exit 0
fi

# Confirm the image manifest is actually published before touching compose.yaml.
if ! docker manifest inspect "$IMAGE:$latest" >/dev/null 2>&1; then
    log "tag $latest exists but $IMAGE:$latest is not published yet — retrying next tick"
    exit 0
fi

log "updating: ${current:-none} -> $latest"
exec sh "$SRC/deploy/ec-deploy-release.sh" "$latest" "$APP"
