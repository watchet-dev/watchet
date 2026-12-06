UPDATE servers SET token_hash = zeroblob(32), token_prefix = 'wta_fixture_', token_gen = 1, enrolled_ms = 2
WHERE id = 'fixture-server';
INSERT INTO sites (id, workspace_id, name, url, check_ssl, created, updated)
VALUES ('site', 'workspace', 'Seed', 'https://seed.example.test', 1, 1, 1);
INSERT INTO site_state (site_id, status, status_since_ms) VALUES ('site', 'up', 1);
INSERT INTO site_status_log (site_id, ts_ms, status) VALUES ('site', 1, 'up');
INSERT INTO site_checks (site_id, ts_ms, trigger, interval_s, ok, latency_ms) VALUES ('site', 1, 0, 60, 1, 42);
INSERT INTO site_checks_1h VALUES ('site', 0, 1, 0, 0, 0, 0, 0, 0, 0);
INSERT INTO ssl_targets (id, workspace_id, host, auto_created, created, updated)
VALUES ('ssl', 'workspace', 'seed.example.test', 1, 1, 1);
INSERT INTO ssl_target_sites VALUES ('ssl', 'site');
