INSERT INTO servers (id, workspace_id, name, created, updated)
VALUES ('fixture-server', 'workspace', 'Seed', 1, 1);
INSERT INTO agent_commands (id, server_id, name, state, timeout_s, created)
VALUES ('01ARZ3NDEKTSV4RRFFQ69G5FAV', 'fixture-server', 'agent.info', 'pending', 30, 1);
