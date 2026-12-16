# Heartbeats

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S10-A1 | On a running hub, a heartbeat with a one-minute period and grace: curl a success, a start then a success (duration shown), a failure (incident opens), a success (incident resolved), no ping for two minutes (missed incident opens after the grace), then regenerate the URL and ping the old one (404). | pending | | |
| S10-UI-1 | In English and Russian: create a heartbeat with a period and one with a cron expression (next runs shown), edit both, open the list and the detail page, copy the ping URL, regenerate it with the password, pause and resume, mute and unmute, and watch a missed run go down and a ping bring it back up. | pending | | |
