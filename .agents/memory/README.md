# Project memory

What a future session needs about **this project** and cannot recover from
the code or git. Generic rules that travel between projects live in the
workflow section of `AGENTS.md` and in the owner's own setup.

**Not auto-loaded.** Read this index, then only the files the task touches.

Acceptance criteria are not kept here: they live in the stage specs under
`docs/spec/impl/stage-N/` and their evidence in `docs/evidence/` (one file per stage).
Backlog goes to `docs/todo.md`, planned features to `docs/roadmap.md`.

## Index

| File | Holds | Read when |
|---|---|---|
| `checks.md` | Check commands and when to run them, what the agent may run on the local hubs | running checks or the app |
| `architecture.md` | Stack and versions, UI language, personal-data stance, environments, where the human docs live | the task crosses modules or touches infrastructure |
| `decisions.md` | Decisions with a date and a reason, rejected options | before proposing an approach or a dependency |
| `conventions.md` | Conventions that hold only in this project; mistakes a session already made here | writing code or tests |

## How to write

- Record only the kinds of entry the workflow lists (`AGENTS.md`, "Memory
  and docs"): why, outside the repo, not searchable, a mistake that
  happened. A decision carries a date and a reason.
- A few lines per fact, imperative or declarative, no narrative of how it was
  found.
- Describe the project as it is now. An entry the task made wrong is
  rewritten or deleted in the same change; git keeps the history.
- One fact lives in one file. Elsewhere, link to it. Stage decisions stay in
  `docs/evidence/` (one file per stage); do not copy them here.
- English. Paths relative to the project root; a file, function, or route
  name is checked in the code before it is written down.

## Revision

Updating entries the current task changed is part of the task. So is
deleting, in the files the task opened, an entry of a kind the workflow does
not list or a duplicate of a fact held elsewhere — named in the report.
Deleting from `decisions.md`, merging files, or revising other files is a
revision and happens only with the user's explicit approval.
