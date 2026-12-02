INSERT INTO users (id, email, password_hash, name, created, updated)
VALUES ('user', 'seed@example.test', '$argon2id$fixture', 'Seed', 1, 1);
INSERT INTO sessions (id, user_id, token_hash, created_ms, last_seen_ms, idle_expires_ms, expires_ms)
VALUES ('session', 'user', zeroblob(32), 1, 1, 2, 3);
UPDATE settings SET public_url = 'https://seed.example.test';
INSERT INTO counters VALUES ('seed', 42);
INSERT INTO workspaces (id, name, slug, created, updated)
VALUES ('workspace', 'Seed', 'seed', 1, 1);
INSERT INTO workspace_members VALUES ('workspace', 'user', 'developer', 1, 1);
INSERT INTO invites (id, workspace_id, email, role, token_hash, created_by, created_ms, expires_ms)
VALUES ('invite', 'workspace', 'invite@example.test', 'observer', zeroblob(32), 'user', 1, 2);
INSERT INTO audit_log (ts_ms, actor, workspace_id, action)
VALUES (1, 'user', 'workspace', 'fixture.seed');
