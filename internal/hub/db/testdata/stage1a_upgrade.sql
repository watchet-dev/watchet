INSERT INTO notification_channels (id, workspace_id, name, type, config, created, updated)
VALUES ('seed', 'workspace', 'Seed', 'telegram', '{}', 1, 1);
INSERT INTO alert_rules (id, workspace_id, name, kind, target_type, created, updated)
VALUES ('seed', 'workspace', 'Seed', 'test_kind', 'server', 1, 1);
INSERT INTO alert_rule_channels VALUES ('seed', 'seed');
INSERT INTO incidents (id, workspace_id, source_type, source_id, kind, rule_id, severity, state, dedupe_key, url, started_ms, last_seen_ms, created, updated)
VALUES ('seed', 'workspace', 'server', 'seed', 'test_kind', 'seed', 'info', 'open', 'seed', '/', 1, 1, 1, 1);
INSERT INTO notifications_log (id, workspace_id, incident_id, channel_id, event, state, title, body, created, updated)
VALUES ('seed', 'workspace', 'seed', 'seed', 'opened', 'skipped', 'Seed', '{}', 1, 1);
INSERT INTO maintenance_state VALUES ('seed', 1);
