# Security policy

## Reporting a vulnerability

Report a vulnerability privately through GitHub: open the repository's **Security** tab and choose
**Report a vulnerability**, or go to
[github.com/watchet-dev/watchet/security/advisories/new](https://github.com/watchet-dev/watchet/security/advisories/new).
Do not open a public issue, pull request or discussion about it.

Include what you can: the version or commit, the part affected (hub, agent, agent installer, web UI), the steps
to reproduce it and the impact you see.

## What happens next

A maintainer answers in the private advisory, confirms the problem or explains why it is not one, and agrees
with you on a fix and a disclosure date. The published advisory credits you unless you ask otherwise.

## Supported versions

Only the latest release is supported. Fixes go to `main` and ship in the next release; upgrade to get them.

## Scope

In scope: the code in this repository and the release artifacts built from it: the agents, their install
script and the hub image. Out of scope: a hub run by someone else (report it to its operator) and vulnerabilities in
dependencies that Watchet does not expose (report them upstream).
