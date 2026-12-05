#!/bin/sh
set -eu

exec docker run --rm --name "$WATCHET_PROFILE_CONTAINER" --network host \
    --memory 200m --read-only --tmpfs /tmp --cap-drop ALL --security-opt no-new-privileges \
    --user "$(id -u):$(id -g)" \
    --mount "type=bind,source=$WATCHET_PROFILE_BINARY,target=/watchet-fixture,readonly" \
    --mount "type=bind,source=$WATCHET_PROFILE_DATA,target=/data" \
    --mount "type=bind,source=$WATCHET_PROFILE_ROOTS,target=/fixture-roots.pem,readonly" \
    --env WATCHET_HTTP --env WATCHET_PUBLIC_URL --env WATCHET_LOG_FORMAT --env WATCHET_MIN_FREE_MB \
    --env WATCHET_METRICS_TOKEN --env WATCHET_TEST_EGRESS_LOOPBACK --env WATCHET_TEST_HOSTS \
    --env WATCHET_TELEGRAM_API_URL --env WATCHET_TEST_ROOTS=/fixture-roots.pem \
    --entrypoint /watchet-fixture \
    gcr.io/distroless/static-debian12:nonroot@sha256:afa5c872c891853ca7fcf1f12c3edb23f7eeef36189728842dd51042ff57f7ab \
    serve --dir /data
