# API

Scripts can use the same API as the interface: start maintenance before a deploy, list the sites that are down, create
monitors for a new project. They sign in with an **API token**. Every open route, with its fields, is in the
[API reference](api-reference.md).

The API is a **beta** until version 1.0. New fields and routes may appear at any time, so a script ignores fields it does
not know. A change that breaks scripts comes only with a minor release, and the [changelog](../CHANGELOG.md) names it.

## Make a token

1. Open **Account → API tokens** and choose **Create token**.
2. Choose the workspace, a name that says what uses it, and when it ends: after 30, 90 or 365 days, or never.
3. Tick what the token may change. Without a tick it only reads. **May also delete in these areas** is separate: without it the token
   deletes nothing, whatever else it may do, and cannot shorten how long errors and dumps are kept.
4. Enter your password, and a code if you use two-factor sign-in.
5. Copy the token. It is shown only once; the hub stores no copy it could show again.

A token works in one workspace and never does more than you can do there yourself: when you lose a permission, your tokens
lose it too. You can have 5 tokens in each workspace.

## Use it

Send the token in the `Authorization` header. The address is your hub's, `/api/watchet/w/` and the workspace as its pages
show it:

```sh
curl -fsS -H "Authorization: Bearer $WATCHET_TOKEN" \
  "https://watchet.example.com/api/watchet/w/client-a/sites?status=down"
```

Silence alerts for ten minutes around a deploy, with a token that has `maintenance.manage`:

```sh
curl -fsS -X POST -H "Authorization: Bearer $WATCHET_TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "Deploy", "duration_min": 10, "all": true, "rid": "deploy-1842"}' \
  "https://watchet.example.com/api/watchet/w/client-a/maintenance/start"
```

`rid` is an ID of your choice for this request. When the answer is lost and the script sends it again with the same `rid`,
no second window starts. The reference shows which requests take it.

Lists come in pages: `limit` sets how many items, and `next_cursor` of an answer, sent back as `cursor`, gets the next page.
It is `null` on the last one.

## Errors

An error has a `code` for the script and a `message` for a person:

```json
{ "code": "token_delete", "message": "this API token may not delete", "request_id": "01JF8Q4A2B3C4D5E6F7G8H9J0K" }
```

| Status | Code | What to do |
|---|---|---|
| 400 | `validation` | `fields` names the fields that are wrong |
| 401 | `unauthenticated` | The token is unknown, revoked or expired, or its owner's account is disabled |
| 403 | `forbidden` | The token, or its owner, does not have the permission |
| 403 | `token_delete` | The token may not delete |
| 403 | `token_not_allowed` | This route is only for the interface |
| 404 | `not_found` | There is no such object, or the token belongs to another workspace |
| 429 | `rate_limited` | A token has 120 requests at once and gets two more every second, and some routes have limits of their own; wait as `Retry-After` says |
| 503 | `busy` | Try again shortly |

## What tokens cannot do

Everything the interface asks a password for, commands to servers, the storage of backups and access to dumps, members and
invites, changes of notification channels, and the administration of the hub.

## Keep tokens safe

- Keep a token where your scripts keep their other secrets, never in a repository.
- Give each script its own token with only the permissions it needs, so that you can revoke one without the others.
- **Account → API tokens** shows when each token was last used. **Revoke** stops it at once. The owner of a workspace sees
  the tokens of all its members in the workspace's settings and can revoke them.
- A new password does not revoke your tokens. If someone else knew your password, revoke them too.
- The audit log names the token next to the person it belongs to.
- After the hub is restored from a backup of its own, all tokens are gone: make new ones.
