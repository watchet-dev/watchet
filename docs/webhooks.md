# Webhooks

A webhook channel sends each alert as one signed JSON request to a URL of yours: a chat bridge, an incident tool,
a script. How to add one is in [alerting.md](alerting.md#webhook). This page is the format the receiver gets.

## Request

The hub sends `POST` (or `PUT`, if the channel says so) with these headers:

| Header | Value |
|---|---|
| `Content-Type` | `application/json` |
| `User-Agent` | `Watchet` |
| `X-Watchet-Event` | the event, as in the body |
| `X-Watchet-Delivery` | the ID of this message, the same on every retry |
| `X-Watchet-Signature` | `sha256=` and the hex HMAC-SHA256 of the body, keyed with the channel's secret |

plus the headers set on the channel, for example `Authorization`. Redirects are not followed.

## Body, version 1

```json
{
  "version": 1,
  "event": "incident.opened",
  "severity": "critical",
  "title": "example.com is down",
  "body": "Workspace: Client A\nReason: HTTP 502\nSince 14:05",
  "url": "https://watchet.example.com/w/client-a/sites/01JF8Q1W3E5R7T9Y2U4I6O8P0A",
  "source": { "type": "site", "id": "01JF8Q1W3E5R7T9Y2U4I6O8P0A", "name": "example.com" },
  "incident": {
    "id": "01JF8Q3Z6V2K9X4M7N1P5R8T0B",
    "kind": "site_down",
    "started_at": "2026-12-21T14:05:00Z",
    "resolved_at": null,
    "duration_s": null
  },
  "delivery_id": "01JF8Q4A2B3C4D5E6F7G8H9J0K",
  "sent_at": "2026-12-21T14:05:03Z"
}
```

| Field | Meaning |
|---|---|
| `version` | `1`. A change that breaks a receiver gets a new version. |
| `event` | `incident.opened`, `incident.escalated` (a worse severity), `incident.reminder`, `incident.resolved`, `incident.point` (a single notice, such as a new error issue), `report` (an uptime report, sent by [schedule](status-pages.md#send-reports-by-schedule) or [once](status-pages.md#reports)), `test` or `summary` (alerts folded into one message when a channel gets more than 20 a minute). |
| `severity` | `info`, `warning` or `critical`. |
| `title`, `body` | The message as Telegram and email show it, in the channel's language and time zone: plain text, the body's lines separated by `\n`. |
| `url` | The page of the object in Watchet (a site, a server, an error issue); a path without the host while the hub has no public URL, empty for a test and a summary. For a report, the report in Watchet. |
| `source` | What the alert is about: `type` (`site`, `heartbeat`, `ssl`, `server`, `error_project`, `backup_job`, `backup_repo`, `workspace`, `hub`), `id` and `name`. `null` for a report, a test and a summary. |
| `incident` | The incident: `id`, `kind` (such as `site_down`, `ssl_expiry`, `cpu`), `started_at`, and once resolved `resolved_at` and `duration_s` (whole seconds); both `null` while it is open. `null` for a report, a test and a summary. |
| `report` | Only in a report that sends everything: its figures, see [below](#reports). |
| `delivery_id` | The same as `X-Watchet-Delivery`. |
| `sent_at` | When this attempt was sent. |

Times are RFC 3339 in UTC. New fields may appear in version 1; a receiver ignores fields it does not know.

### Reports

A `report` event that sends everything, not a summary, carries the figures of the report:

```json
"report": {
  "from": "2026-11-01",
  "to": "2026-11-30",
  "time_zone": "Europe/Berlin",
  "uptime": 99.981,
  "sites": [
    {
      "id": "01JF8Q1W3E5R7T9Y2U4I6O8P0A", "name": "example.com", "uptime": 99.962,
      "down_s": 984, "maintenance_s": 3600, "no_data_s": 0, "outages": 2, "avg_ms": 143
    }
  ]
}
```

`from` and `to` are the first and the last day. `uptime` is a percentage, `null` without data; the fields ending in
`_s` are whole seconds.

## Signature

The hub creates the channel's secret when the channel is saved and shows it once; **New secret** in the channel's
form replaces it, and the old one stops working at once. The secret is the key as it is shown: use the text, do
not decode it.

Check the signature over the raw body, before parsing the JSON, and compare in constant time:

```python
import hashlib, hmac

def verified(secret: str, body: bytes, header: str) -> bool:
    expected = "sha256=" + hmac.new(secret.encode(), body, hashlib.sha256).hexdigest()
    return hmac.compare_digest(expected, header)
```

```go
func verified(secret string, body []byte, header string) bool {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	expected := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	return hmac.Equal([]byte(expected), []byte(header))
}
```

From a shell: `printf '%s' "$BODY" | openssl dgst -sha256 -hmac "$SECRET"` prints the hex part.

## Answers and retries

Any 2xx answer means delivered. Anything else, or no answer within 15 seconds, fails the attempt; the hub tries
again after 10 seconds, 1 minute and 5 minutes, and after a 429 or 503 no sooner than its `Retry-After` (at most
an hour). Then the message is marked failed in **Notifications → History**.

A message can arrive more than once: after a retry whose first attempt reached the receiver, or after a hub
restart. Use `X-Watchet-Delivery` to drop repeats.

## Which addresses work

A workspace's webhook cannot reach private networks unless a hub admin allows private targets for that workspace;
a hub channel (Admin → Hub alerts) can reach LAN, Tailscale and Docker networks. Loopback, link-local, cloud
metadata and broadcast addresses are refused for every channel. See [Private targets](alerting.md#private-targets).
