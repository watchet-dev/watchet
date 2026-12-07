#!/bin/sh
set -eu

# CLI commands such as create-admin run inside the serving container. A second docker run would reuse
# the container name, and the host --dir path does not exist inside the container.
if [ "${1:-}" != serve ]; then
    skip=0
    for arg do
        shift
        if [ "$skip" = 1 ]; then
            skip=0
        elif [ "$arg" = --dir ]; then
            skip=1
        else
            set -- "$@" "$arg"
        fi
    done
    exec docker exec -i "$WATCHET_PROFILE_CONTAINER" /watchet-fixture "$@" --dir /data
fi

docker rm -f "$WATCHET_PROFILE_CONTAINER" >/dev/null 2>&1 || true
exec docker run --rm --name "$WATCHET_PROFILE_CONTAINER" --network host \
    --memory 200m --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges \
    --user "$(id -u):$(id -g)" \
    --mount "type=bind,source=$WATCHET_PROFILE_BINARY,target=/watchet-fixture,readonly" \
    --mount "type=bind,source=$WATCHET_PROFILE_DATA,target=/data" \
    --mount "type=bind,source=$WATCHET_PROFILE_ROOTS,target=/fixture-roots.pem,readonly" \
    --env WATCHET_HTTP --env WATCHET_PUBLIC_URL --env WATCHET_LOG_FORMAT --env WATCHET_MIN_FREE_MB \
    --env WATCHET_METRICS_TOKEN --env WATCHET_TEST_EGRESS_LOOPBACK --env WATCHET_TEST_HOSTS --env WATCHET_BACKUP_MIN_FREE_GB \
    --env WATCHET_TELEGRAM_API_URL --env WATCHET_TEST_ROOTS=/fixture-roots.pem \
    --entrypoint /watchet-fixture \
    gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab \
    serve --dir /data
