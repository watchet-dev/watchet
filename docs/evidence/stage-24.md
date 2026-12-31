# Error spikes and releases

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S24-UI-1 | On the Errors page and on a project's page open the release menu: the releases, newest first, the search, a name that matches nothing; pick one, reload, combine it with another filter, clear it; a project without releases; the same in Russian. | Pass: the releases come newest first with their age, the search narrows them, a name nobody sent says that no release matches, and above 50 the menu says that the search finds the older ones. By keyboard: typing a name and one Enter picks it, the arrows move, Esc keeps the choice. The choice is in the address, survives a reload, combines with the level and the status and is cleared from the menu. A project without releases says how to set one. A long name is cut and shown whole on hover. The same in Russian. | 2026-12-31 | 287b512d |
| S24-UI-2 | In a project's settings turn spikes on together with another field and save once, reload, turn them off; the rule on the Rules tab; a member who may not change alert rules; the same in Russian. | Pass: off at first; the switch and the environments went with one save and stayed after a reload, and the Rules tab showed the override of the project. An issue with 55 events opened its incident within 5 minutes and names the count and the place, not the text of the error. Turned off, the override is off. A member who may not change alert rules sees the switch disabled with the reason and saves the other fields. The texts in Russian too; the reason of an incident is in English, as for every kind. | 2026-12-31 | 287b512d |
| S24-UI-3 | In the DSN dialog and in the Setup section open every SDK: each shows how to set the release; the same in Russian. | Pass: Laravel, JavaScript, Node.js, Python and Go show the setting in the Setup section and in the dialog of a new project; the Setup section also in Russian. | 2026-12-31 | 287b512d |

## Decisions

| IDs | Decision |
| --- | --- |
| S24-SPK-2 | The last hour is estimated from two clock hours, because the hub keeps counts per hour. Rejected: counting stored events, of which an issue keeps 50, and a table with counts per minute. |
| S24-SPK-5 | At most 20 open spike alerts per project, as many as new errors may send in ten minutes (`S4-ALR-3`): a bad deploy makes many issues spike at once. |
| S24-SPK-6 | The level and the environments of a project apply to the issue as a whole, since the hourly counts know neither. |
| S24-REL-2 | 1000 releases per project and 100 per issue, the ones not seen for the longest time go first: an app that sends a unique release with every event cannot fill the database. |
| S24-REL-6 | "Next" means first seen after the resolve. Rejected: comparing versions, which says nothing about commit hashes. |
