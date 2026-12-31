# Container history and fan speeds

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S25-CH-5 | Turn the history on in the settings of a server and in the add dialog; open the drawer of a running and of a stopped container, change the range, turn the history off and open it again; the same in Russian and as a member without the right to manage servers. | pending | | |
| S25-FAN-5 | Open the Overview tab of a server with several fans, one of which stands still, and of a server without fans; show a hidden line, change the range; the same in Russian. | pending | | |

## Measurements

| Check | Result |
| --- | --- |
| `make test-storage RACE=0` | Passed with one fan per server in the fixture. Raw and minute tables used 70,602,752 bytes (80 MB limit), hourly tables 49,766,400 bytes (50 MB limit, so the next hourly table needs a new limit). The container history is not in the fixture: it is off by default. |

## Decisions

| IDs | Decision |
| --- | --- |
| S25-CH-1, S25-CH-2 | CPU and memory only, no network; off by default and per server (owner, 2026-12-31). |
| S25-CH-3 | Minutes follow the other minute metrics, hours have their own setting of 30 days (owner, 2026-12-31). |
| S25-CH-1 | The key starts with the time like that of the other metrics tables, not with the container as first planned: a roll-up and a prune read one hour of a server, and that stays cheap. The drawer reads the range of the server and keeps one name. |
| S25-FAN-1, S25-FAN-2 | Revolutions per minute, no alert, 0 for a standing fan, nothing on a server without fans (owner, 2026-12-31). |
| S25-FAN-5 | A board lists its empty fan headers as fans that read 0, and nothing tells them from a fan that stands still. The chart therefore hides at first what did not turn in the range instead of leaving it out. |
