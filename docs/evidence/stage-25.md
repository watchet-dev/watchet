# Container history and fan speeds

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S25-CH-5 | Turn the history on in the settings of a server and in the add dialog; open the drawer of a running and of a stopped container, change the range, turn the history off and open it again; the same in Russian and as a member without the right to manage servers. | Pass: the setting stays after a reload and is in the add dialog. A running container shows both charts for every preset and a custom range, a stopped one says that there is no data. With the history off the drawer says so and leads to the settings, without that button for the member. Nothing is cut at 390x844, and nothing is left in English in Russian. | 2026-12-31 | 18195dcc |
| S25-FAN-5 | Open the Overview tab of a server with several fans, one of which stands still, and of a server without fans; show a hidden line, change the range; the same in Russian. | Pass: the fans that turned show, the two that never did are in the legend, and a press draws their line at 0. The servers without fans have no chart. The axis follows a change of the language without a reload. | 2026-12-31 | 18195dcc |

## Measurements

| Check | Result |
| --- | --- |
| `make test-storage RACE=0` | Passed with one fan per server in the fixture. Raw and minute tables used 70,602,752 bytes (80 MB limit), hourly tables 49,766,400 bytes (50 MB limit, so the next hourly table needs a new limit). The container history is not in the fixture: it is off by default. |
| Delete a server with 540,000 minute rows of container history (S3-MNT-3) | 0.9 s in the delete transaction, so it needs no smaller steps. |

## Decisions

| IDs | Decision |
| --- | --- |
| S25-CH-1, S25-CH-2 | CPU and memory only, no network; off by default and per server (owner, 2026-12-31). |
| S25-CH-3 | Minutes follow the other minute metrics, hours have their own setting of 30 days (owner, 2026-12-31). |
| S25-CH-1 | The key starts with the time like that of the other metrics tables, not with the container as first planned: a roll-up and a prune read one hour of a server, and that stays cheap. The drawer reads the range of the server and keeps one name. |
| S25-FAN-1, S25-FAN-2 | Revolutions per minute, no alert, 0 for a standing fan, nothing on a server without fans (owner, 2026-12-31). |
| S25-FAN-5 | A board lists its empty fan headers as fans that read 0, and nothing tells them from a fan that stands still. The chart therefore hides at first what did not turn in the range instead of leaving it out. |
