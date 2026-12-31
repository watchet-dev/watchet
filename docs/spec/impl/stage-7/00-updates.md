# Stage 7. Remote Linux agent updates

This supersedes the Stage 1 reservation of agent.update. Manual installs and upgrades use the install script of the
release ([Stage 8](../stage-8/00-releases.md)).

- **S7-API-1** Only members with servers.commands in the owning workspace may request an update. Reject caller arguments. Reuse the command ID of an active update, whatever its target, or of a completed update to the same target while the agent reports that version (an agent restored from an older snapshot is updated again).
- **S7-API-2** Persist downloading, verifying and restarting until the terminal result.
- **S7-API-3** A hub advertises its agent release (S8-HUB-2) as the remote target. A build without one advertises none and rejects agent.update with update_disabled.
- **S7-UPD-1** Require a strictly newer stable numeric target. A current build after a tag (`0.1.0-5-gabc123`) counts as newer than that tag; builds without a tag (`dev`, `main`) are never updated.
- **S7-UPD-2** Accept only canonical JSON with a version. Reject overrides, scripts and payloads before downloading.
- **S7-SRC-1** Only the compiled HTTPS GitHub repository, version and local architecture determine the asset path. An empty repository disables downloads.
- **S7-SRC-2** Bound downloads and require a matching SHA-256 entry in SHA256SUMS from the same release. Recheck staged bytes against a fresh copy before replacement.
- **S7-UPD-3** Replace atomically. Confirm only after reconnect. Restore the previous binary on the next start after timeout.
- **S7-UPD-4** Redelivery preserves command and result IDs without repeating the operation.
- **S7-UI-1** Offer remote updates only for an advertised newer release. Require permission to act. Show progress and terminal states in Commands. [manual]
- **S7-UI-2** The dialogs "Update agent" (the remote update and the command to run) warn while a `backup.run` of the server is acked: the restart stops the backup, and it starts again from the beginning. The update does not wait for it. [manual]
- **S7-A1** Exercise the installed systemd timeout and rollback hooks in Docker. [manual]
