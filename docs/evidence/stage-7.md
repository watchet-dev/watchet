# Remote agent updates

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S7-UI-1 | Run Vitest via make webcheck. Check Commands in English and Russian while disabled. Once enabled, check observer and developer access, confirmation, progress and checksum failure. | pending | | |
| S7-UI-2 | With a backup running and without one, open both dialogs in English and Russian: the warning shows only while it runs. | pending | | |
| S7-A1 | Run make installtest RACE=0 on a Docker host with systemd support. The fixture simulates a swap without confirmation and checks rollback. | pending | | |
