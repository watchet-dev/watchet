# Sentry fixture captures

The synthetic apps and capture commands are in [test/sdk](../../../../../test/sdk/README.md). The Laravel captures were recorded on 2026-12-06 and the browser captures on 2026-12-07.

| Fixtures | SDK and capture |
| --- | --- |
| `laravel-boom`, `laravel-chained`, `laravel-message`, `laravel-private` | Sentry Laravel 4.31.0 and Sentry PHP 4.39.0 on Laravel 12.75.0 and PHP 8.4.27. The original requests use gzip and `X-Sentry-Auth`. |
| `browser-typeerror`, `browser-rejection`, `browser-message` | Browser SDK 10.22.0 from the pinned CDN bundle in Chrome 158 on macOS. The page was served from another host over the LAN; its address was replaced with the loopback receiver address `127.0.0.1:8086` in the bodies and request metadata. The requests are uncompressed `text/plain` with the key in the query. |
| `store-legacy` | Handwritten synthetic legacy store event. |

`request.json` holds the request metadata with the synthetic key replaced by `<key>` in the headers and query. `body.bin` preserves the wire body, including the compression used by the SDK.
