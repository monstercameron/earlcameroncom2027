#!/bin/sh
# ec-deploy-release.sh — pin an immutable v* image tag for earlcameron.com and
# roll it out with a blocking healthcheck gate.
#
# Records the previous tag in .previous-tag so rollback is just another release:
#   sh /opt/earlcameron2027/src/deploy/ec-deploy-release.sh "$(cat /opt/earlcameron2027/.previous-tag)"
#
# Usage:
#   sh ec-deploy-release.sh v1.0.0 [/opt/earlcameron2027]
set -eu

TAG="${1:-}"
APP_DIR="${2:-/opt/earlcameron2027}"
HEALTH_RETRIES="${EC_HEALTH_RETRIES:-30}"
HEALTH_INTERVAL="${EC_HEALTH_INTERVAL:-5}"
CONTAINER_NAME="${EC_CONTAINER_NAME:-earlcameron2027}"
IMAGE_REPO="ghcr.io/monstercameron/earlcameroncom2027"

log() { printf '[ec-deploy-release] %s\n' "$1"; }
die() { printf '[ec-deploy-release] ERROR: %s\n' "$1" >&2; exit 1; }

[ -n "$TAG" ] || die "usage: ec-deploy-release.sh <vX.Y.Z> [app-dir] — no tag given"
case "$TAG" in
    latest) die "refusing to deploy 'latest' — pin an immutable v<semver> tag" ;;
    # The tag goes into a sed program and a compose file below.
    *[!A-Za-z0-9.-]*) die "refusing tag '$TAG' — expected v<semver>" ;;
esac
printf '%s\n' "$TAG" | grep -Eq '^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$' \
    || die "refusing non-version tag '$TAG' — expected v<semver>"

COMPOSE_FILE="$APP_DIR/compose.yaml"
[ -f "$COMPOSE_FILE" ] || die "$COMPOSE_FILE missing"

cd "$APP_DIR"
log "deploying tag: $TAG"

prev=$(grep -oE 'earlcameroncom2027:[^[:space:]]+' "$COMPOSE_FILE" | head -n1 | sed 's/^.*://; s/}$//' || true)
if [ -n "$prev" ] && [ "$prev" != "$TAG" ]; then
    echo "$prev" > "$APP_DIR/.previous-tag"
    log "recorded previous tag for rollback: $prev"
fi

# Pin the immutable tag directly on the image: line (handles both plain and ${IMAGE:-...} forms).
sed -i -E "s|^([[:space:]]*image:[[:space:]]*).*earlcameroncom2027:.*|\1${IMAGE_REPO}:${TAG}|" "$COMPOSE_FILE"
grep -q "${IMAGE_REPO}:${TAG}" "$COMPOSE_FILE" \
    || die "failed to write ${IMAGE_REPO}:${TAG} into $COMPOSE_FILE — check the image: line format"
log "compose.yaml now pins $TAG"

log "pulling ${IMAGE_REPO}:${TAG}..."
docker compose -f "$COMPOSE_FILE" pull

log "recreating container..."
docker compose -f "$COMPOSE_FILE" up -d --remove-orphans

prune_old_images() {
    keep_cur=$(docker image inspect -f '{{.Id}}' "${IMAGE_REPO}:${TAG}" 2>/dev/null || true)
    keep_prev=""
    if [ -f "$APP_DIR/.previous-tag" ]; then
        prev_tag=$(tr -d '\r\n' < "$APP_DIR/.previous-tag")
        if [ -n "$prev_tag" ]; then
            keep_prev=$(docker image inspect -f '{{.Id}}' "${IMAGE_REPO}:${prev_tag}" 2>/dev/null || true)
        fi
    fi

    # Keep only the active release and the single previous backup image recorded
    # in .previous-tag; remove older tags/digests of this repo to prevent disk spam.
    docker images --no-trunc --format '{{.ID}} {{.Repository}}:{{.Tag}}' "$IMAGE_REPO" 2>/dev/null | while read -r img_id ref; do
        [ -n "$img_id" ] || continue
        if [ "$img_id" = "$keep_cur" ] || { [ -n "$keep_prev" ] && [ "$img_id" = "$keep_prev" ]; }; then
            continue
        fi
        case "$ref" in
            *":<none>") target="$img_id" ;;
            *)          target="$ref" ;;
        esac
        log "pruning old image: $target"
        docker rmi "$target" >/dev/null 2>&1 || true
    done
}

# SQLite has one writer, so compose's stop-then-start recreate gap is intentional.
log "waiting for healthy (up to $((HEALTH_RETRIES * HEALTH_INTERVAL))s)..."
i=0
while [ "$i" -lt "$HEALTH_RETRIES" ]; do
    status=$(docker inspect -f '{{.State.Health.Status}}' "$CONTAINER_NAME" 2>/dev/null || echo "starting")
    case "$status" in
        healthy)
            log "healthy after $((i * HEALTH_INTERVAL))s"
            prune_old_images
            log "deploy of $TAG complete"
            exit 0
            ;;
        unhealthy)
            log "container reported UNHEALTHY — last 50 log lines:"
            docker compose -f "$COMPOSE_FILE" logs --tail=50 || true
            die "release $TAG never became healthy (unhealthy) — roll back with: sh $0 \$(cat $APP_DIR/.previous-tag)"
            ;;
    esac
    i=$((i + 1))
    sleep "$HEALTH_INTERVAL"
done

log "timed out waiting for healthy — last 50 log lines:"
docker compose -f "$COMPOSE_FILE" logs --tail=50 || true
die "release $TAG never became healthy within $((HEALTH_RETRIES * HEALTH_INTERVAL))s — roll back with: sh $0 \$(cat $APP_DIR/.previous-tag)"
