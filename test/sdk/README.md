# Stage 4 SDK fixtures

Run from the repository root. The fixture applications send synthetic errors and messages to either the loopback capture server or a dedicated error project on the dev hub.

## Capture server

Start one receiver for each case. The destination directory must be empty or absent for that case.

```sh
go run ./tools/sentrycapture -name laravel-boom
```

The receiver listens on `127.0.0.1:8086`. Use this synthetic DSN for capture:

```sh
export SENTRY_LARAVEL_DSN=http://0123456789abcdef0123456789abcdef@127.0.0.1:8086/1
```

## Laravel

Install the pinned packages with the official Composer image and start the official PHP image. The PHP service binds the app to loopback.

```sh
docker compose -f test/sdk/laravel/compose.yaml run --rm --user "$(id -u):$(id -g)" composer install --no-interaction
docker compose -f test/sdk/laravel/compose.yaml run --rm --user "$(id -u):$(id -g)" php
```

Start the receiver with the name corresponding to the request before running each command. The exception routes return HTTP 500 to the caller.

```sh
curl -H 'Accept: application/json' http://127.0.0.1:8087/boom
curl -H 'Accept: application/json' http://127.0.0.1:8087/boom-chained
curl -H 'Accept: application/json' http://127.0.0.1:8087/message
curl -H 'Accept: application/json' -H 'Cookie: fixture_cookie=synthetic-cookie' \
  -H 'Authorization: Bearer synthetic-authorization' --data 'password=synthetic-password' \
  http://127.0.0.1:8087/private
```

The capture names are `laravel-boom`, `laravel-chained`, `laravel-message`, and `laravel-private`. For the dev-hub check, set `SENTRY_LARAVEL_DSN` to the project's HTTPS DSN and repeat the requests.

## Browser

Start the receiver with `-name browser-typeerror -out /tmp/watchet-browser-captures`. In a desktop browser, open
`http://127.0.0.1:8086/?dsn=http%3A%2F%2F0123456789abcdef0123456789abcdef%40127.0.0.1%3A8086%2F1` and click **Throw TypeError**. Restart the receiver with `-name browser-rejection` and then `-name browser-message`, keeping the same output directory. Reload and click **Reject a promise** and **Send message** respectively. Use a URL-encoded dev project HTTPS DSN in the same page URL for the live cross-origin test.

Disable content blockers for the page: they block the CDN bundle and the envelope requests. Keep the browser cache off while capturing. A cached copy of the page script without the `BrowserSession` filter sends a session envelope first, and the receiver saves that instead of the event. Check that the second line of each `body.bin` is `{"type":"event"}`.

For the Node fetch-transport variant, supply a local copy of the pinned CDN bundle and run the matching command against the receiver for each case.

```sh
curl --fail --silent --show-error https://browser.sentry-cdn.com/10.22.0/bundle.min.js -o /tmp/watchet-sentry-browser-10.22.0.js
node test/sdk/browser/capture.mjs /tmp/watchet-sentry-browser-10.22.0.js typeerror "$SENTRY_LARAVEL_DSN"
node test/sdk/browser/capture.mjs /tmp/watchet-sentry-browser-10.22.0.js rejection "$SENTRY_LARAVEL_DSN"
node test/sdk/browser/capture.mjs /tmp/watchet-sentry-browser-10.22.0.js message "$SENTRY_LARAVEL_DSN"
```
