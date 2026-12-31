# Hub internals

Pages for people who change Watchet itself. The user guides are listed in the
[README](../../README.md#documentation); how to set up a checkout and send a change is in
[CONTRIBUTING.md](../../CONTRIBUTING.md).

- [Architecture](../architecture.md): goal, glossary, the shape of the hub, canonical values, conventions and
  the owner's decisions.
- [Implementation specs](../spec/impl/README.md): the requirements of every area, with the IDs tests carry.
- [Agent link](agent-link.md): the WebSocket protocol between hub and agent and how to extend it.
- [Alerting engine](alerting.md): incidents, the transaction rule, delivery and how to add a notifier.
- [Dependencies](../deps.md): every third-party Go module and why it is there.
- [Design system](../../DESIGN.md) and its [app layer](../design/app.md).

## Backend extension points

- Append an app module in [the registry](../../internal/hub/app/registry.go). Modules register routes, hooks,
  health checks and jobs before start. Shutdown is in reverse registration order.
- Keep SQL in stores. Use `db.Write` for normal writes, `db.WriteLow` for background work (cleanup, detection,
  repairs) and `db.WriteGrowth` for new data the hub refuses while its disk is low. Run post-commit work through
  `Tx.AfterCommit`. Use the batcher for time-series writes.
- Use the shared clock and rate limiter. Register scheduled work in the job runner and component checks in the
  health registry.
- Register every route with a policy. Use `RegisterMachineAuth` for a machine credential and `RegisterAction`
  for access actions. Check access and call the audit writer in the same transaction as a user write.
- Mark a workspace route with `httpx.Open` to let [API tokens](../api.md) call it, unless it asks for a password, runs
  something on a server or hands out a secret. Scripts then depend on its fields: add new ones freely, name a removed or
  renamed one in the changelog. `UPDATE_API_REFERENCE=1 go test ./internal/hub/access -run S26_DOC_1` writes the reference.
  Ask `access.Allowed` for a permission inside a handler, never the membership itself: a token may have fewer rights.
- Extend workspace lifecycle through `OnCreate`, `OnStatusChange`, `OnMemberChange` and `RegisterCounter`.
  Register restore work with `selfbackup.OnRestore`.
- Register encrypted fields with `secrets.RegisterField`. Add settings as typed, namespaced migration columns.

The [foundation spec](../spec/impl/stage-0/00-brief.md) holds the binding interfaces and their checks.
