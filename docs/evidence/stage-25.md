# Container history and fan speeds

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S25-CH-5 | Turn the history on in the settings of a server and in the add dialog; open the drawer of a running and of a stopped container, change the range, turn the history off and open it again; the same in Russian and as a member without the right to manage servers. | pending | | |

## Decisions

| IDs | Decision |
| --- | --- |
| S25-CH-1, S25-CH-2 | CPU and memory only, no network; off by default and per server (owner, 2026-12-31). |
| S25-CH-3 | Minutes follow the other minute metrics, hours have their own setting of 30 days (owner, 2026-12-31). |
| S25-CH-1 | The key starts with the time like that of the other metrics tables, not with the container as first planned: a roll-up and a prune read one hour of a server, and that stays cheap. The drawer reads the range of the server and keeps one name. |
