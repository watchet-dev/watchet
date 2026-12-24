# Working on this project

Rules for anyone working in this repository — a person or an AI agent. The
general part is shared between projects; what is specific to this one is in
"This project" at the end.

<!-- workflow v7: shared rules, updated from the owner's template; project specifics go below the closing marker -->

## Where things are

- `<memory>` is the project memory: facts a session cannot recover from the
  code or git — checks, architecture, decisions, features. Its location is in
  "This project". Read its `README.md`, then only the files for the task;
  never all of it.
- `<memory>/features/<area>.md` holds the area's acceptance criteria. Read it
  only when the task adds or changes behavior of that area, once, at
  Clarify. Touching its code without changing behavior (a refactor, a move,
  a trivial edit) is no reason; for a bug, grep the one criterion
  (`grep -n "REF-" <file>`) instead of reading the file.
- No `<memory>/checks.md` yet: the project is not onboarded. Run no builds,
  static analysis, or project-wide formatting until the checks are agreed.

## Language

- Code, comments, commit messages, PR texts, memory and agent files:
  English.
- UI texts and user-facing error messages: the project's UI language
  (`<memory>/architecture.md`). Human-facing docs (`README.md`, `docs/`) stay
  in the language they are already written in.
- Another language only on the owner's word, for this project: record it in
  "This project" under `Language overrides` (what, which language) and follow
  it from then on.

## Task cycle

Scale the cycle to the task; unsure of the size — ask.

- **Trivial** (classes, spacing, colors, a text, a typo, a config value):
  edit, format, report. No tests, review, or browser check.
- **Small and medium** (one area, known patterns): every step below, one
  pass.
- **Large** (several modules; a new data model, API contract, or integration;
  auth, payments, personal data, or a migration of existing data): the plan
  goes to the owner's private notes outside the repository, never into it,
  and the owner agrees to it before code.

1. **Clarify.** Behavior can go more than one way, or business logic changes:
   read what `<memory>` already decided, then ask in one batch — options and
   a recommendation for each — and agree a short spec before code: goal,
   acceptance criteria as ID lines (format in `<memory>/README.md`), out of
   scope, assumptions. Once agreed, a small task or larger writes the
   criteria into `features/<area>.md` right away (a large one into its plan).
   Ask only
   what changes the result: who uses it, the main and alternative scenarios,
   edge cases and errors, texts, limits, existing data, personal data, scope.
   Never guess a product decision. An unambiguous bug needs no questions.
2. **Branch** (see Git).
3. **Test first** where the Tests section requires it; see the test fail.
4. **Implement** the smallest change that does the task. No unrelated
   refactoring, no speculative options or abstractions.
5. **Check** when the whole task is implemented, in a large task also after
   each subtask (see Checks).
6. **Review once**, after the checks are green: reread the final diff
   against the task's criteria — each one holds, nothing beyond them; a
   large task gets a separate review. No review after each step.
7. **Record**: memory and docs (see Memory and docs).
8. **Report**: what changed, check results, what was not verified, and
   memory changes: briefly, in full sentences. Other work you noticed and think
   worth doing is listed at the end, not done.

## Definition of done

1. Behavior matches what was agreed, nothing extra.
2. Tests the Tests section requires exist, were seen failing, and pass;
   every criterion of the task has a test naming its ID or a `[live]` /
   `[manual]` tag.
3. The full check run from `<memory>/checks.md` is green — claimed only with
   its output.
4. No leftovers: debug output, commented-out code, unused imports or files.
5. Reviewed once; nothing blocking left open.
6. Memory and docs updated.
7. A user-visible change was checked live when the app is running — unless
   the task is trivial or the owner checked it themselves.
8. The report names everything not done or not verified.

## Tests

- **Test first** for business logic, backend behavior (endpoints, services,
  jobs, commands), and frontend logic (utils, hooks with logic, data
  transformation). A bug gets a failing test that reproduces it before the
  fix.
- **No tests** for markup, styling, configs, framework behavior, or UI
  components: the type checker covers that layer. Logic stuck inside a
  component — extract it into a function or hook and test that.
- A test of an acceptance criterion carries its ID in the test name:
  `it('REF-2 rejects a refund over the remaining amount')`,
  `test_REF_2_rejects_refund_over_remaining`.
- Test behavior through the public interface (HTTP response and database
  state; input → output), never internals. One test per behavior: none that
  repeats another or can fail only if the framework breaks.
- Frameworks and project conventions: `<memory>/checks.md`,
  `<memory>/conventions.md`.

## Checks

- Commands, and what may run in Docker: `<memory>/checks.md`.
- **The full run happens once, at the end of the task**: format the changed
  files, then the full run. No formatter, static analysis, or suite runs
  between edits. Several small tasks given together are one batch.
- **A large task** also gets the targeted checks of the changed files after
  each subtask, before its commit.
- While working, run only the test being written test-first. The exception is
  a bug that is hard to reproduce or a migration of existing data: check as
  much as it needs, at any point.
- No benchmarks, old-versus-new comparisons, or reruns of passing checks
  unless the owner asks.
- A check failed: fix, then rerun only the failed step, not the full run.
  Never rerun a check whose inputs did not change.
- Never format the whole project; format only your own files.
- Fix static analysis and type errors in the code: no new ignores, baseline
  entries, or suppressions (`@ts-ignore`, `any`).

## Git

Other people or agents may be working in this checkout at the same time.

- **Branch first**: before the first edit, `git switch -c <type>/<short>` from
  the base branch. Never commit or push to the base branch.
- **Never without the owner's word**: switch to an existing branch, rebase,
  reset, stash, `git restore`/`checkout` over files, `git clean`,
  force-push, merge, delete a branch.
- **Only your files**: stage by path — never `git add -A`, `git add .`, or
  `commit -a`. A modified file you did not touch is someone else's work: do
  not stage, format, revert, or fix it.
- **Commit at logical checkpoints** on the task branch: a finished task or
  subtask that leaves the project working and passed its checks, with its
  code, tests, docs, and memory together. Unrelated small tasks are separate
  commits.
- **Push, PRs, and merges only on the owner's word.**
- **Conventional Commits**, English, imperative, subject ≤ 72 characters:
  `feat(orders): add partial refunds`. Types: `feat`, `fix`, `refactor`,
  `perf`, `test`, `docs`, `chore`, `build`, `ci`. A body only for the why.
- **Before a commit**: check what is staged. No `.env`, keys, or
  certificates — only `.env.example` with placeholders.
- **Sync** only on request or when a push is rejected: `git fetch`, then
  `git pull --ff-only`. Diverged — stop and ask. After a pull that changed
  manifests, lock files, or migrations: install, migrate.

## Hard limits

- **Rules are not waived**: a decision never overrides a rule (this file,
  `<memory>/conventions.md`, the owner's code rules). When a rule blocks what
  the task needs, propose a change to the rule to the owner first; the code
  follows the changed rule.
- **Dependencies**: before adding any package or tool, ask the owner what it
  is for, why the existing code and packages are not enough, and what the
  option without it costs. Declined ones are in `<memory>/decisions.md`.
- **Secrets**: never read, print, log, or commit `.env`, keys, or tokens.
  Need a value — ask the owner.
- **Data**: `migrate`, never `migrate:fresh` or `db:wipe` or their
  equivalents, unless the owner says so for this task: the dev database holds
  data they entered. Remove records a check created.
- **Heavy or irreversible — the owner runs it** from an exact command you
  give: image builds, `down -v`, any prune, anything that deletes data,
  `sudo`, sign-in windows.
- **Paths** in everything written to the repository are relative to its
  root.

## Memory and docs

- `<memory>` is split by purpose; its `README.md` is the index and says what
  goes where.
- Memory is a pointer, not proof: confirm a fact in the code before relying
  on it. When they disagree, the code wins and the entry is fixed.
- Last step of a task: record a few lines, only of these kinds:
  - **why** — a reason, a rejected option, the owner's decision (code shows
    what, never why);
  - **outside the repo** — behavior of an external service, environments,
    deploy, business rules the owner stated;
  - **not searchable** — places connected without a shared name: wired by
    config, an event, a string, a schedule, a dynamic call;
  - **a mistake that happened** — something a session already got wrong in
    this project; not a pitfall that only might happen;
  - **acceptance criteria** — the agreed behavior of an area, in
    `features/<area>.md`, as ID lines. A `features/` file still in the old
    prose layout is converted only for the area a task changes.

  Anything else — what a class does, where a file lives, a restatement of
  code — is not recorded. Entries the task made wrong are rewritten or
  deleted, not appended to. Nothing new — record nothing.
- A decision changed: update every place that describes it in the same
  change — memory, `README.md`, `docs/`, in-app help.
- Human-facing docs change in the same commit as the code they describe.
- A plan lives outside the repository (the owner's private notes) and only
  as long as its task; it is never committed. Before the PR, move what stays
  true into `<memory>`: decisions and their reasons to `decisions.md`, how
  an area works to `features/`, new conventions to `conventions.md`. Delete
  the plan once the PR is merged.
- Backlog and postponed work go to `docs/todo.md`, not to plans or memory.
- In memory files opened for the task, delete without asking an entry of a
  kind not listed above, or one that repeats a fact held in another file;
  name it in the report. Deleting from `decisions.md`, merging files, or
  revising memory beyond the files the task opened — only with the owner's
  approval.

<!-- /workflow -->

## This project

- Memory (`<memory>`): `.agents/memory/`
- Stack: Go hub and Linux agent, SQLite (WAL); embedded Svelte 5 SPA
- UI language: English source strings with a Russian translation (i18n catalog)
- Language overrides: none
- Base branch: `main`
- Acceptance criteria and plans: the stage specs in `docs/spec/impl/stage-N/` with IDs such as `S3-ING-1`, checked
  by `tools/trace`; owner runs and decisions in `docs/evidence/` (one file per stage). `<memory>/features/` is not used.
- Backlog: `docs/todo.md`; planned features: `docs/roadmap.md`.
- Commits: every commit is signed off (`git commit -s`, DCO, see `CONTRIBUTING.md`), the owner's and agents' included;
  the DCO app checks each pull request (owner, 2026-12-16).
