# One-command hub install

## Decisions

| IDs | Decision |
| --- | --- |
| S13-ADR-1 | Two cases: a domain through Caddy and a private address over `http` (owner, 2026-12-20). Rejected: HTTPS on a bare IP with Let's Encrypt's 6-day IP certificates (private addresses already work over `http`, and a 6-day certificate leaves little room when renewal fails) and `tailscale serve` (more setup for the same reach). |
| S13-ADR-3 | The hub's port is published on the chosen private address only, because Docker's published ports bypass host firewalls such as ufw (owner, 2026-12-20). The cost: the hub does not start while that address is missing (a changed DHCP lease, a VPN up after Docker); S13-A3 checks it on the Pi. |
| S13-DIR-3 | One installer hub per machine: the Compose project name is fixed so that a rerun finds the hub, and a second directory would take over its containers. |

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S13-A2 | On a VPS with a domain pointing to it, Docker and the Compose plugin: pipe `curl -fsSL https://github.com/watchet-dev/watchet/releases/latest/download/install-hub.sh` into `sh`, choose the domain, enter an admin. The script reaches `https://<domain>/api/watchet/health`; sign in with the printed password from another machine; the certificate is a real one. Run the script again on the same directory: it reports the hub and changes nothing. | Pass: the script was built from this commit with `tools/release assets` for hub 0.2.0, since no release carried it yet, and piped into `sh` in a terminal. It took the domain, reached `/api/watchet/health` over HTTPS with a Let's Encrypt certificate and printed the sign-in; the printed password signed in from another device. The rerun printed "The hub is already installed" and "Nothing was changed". The download was checked on 2026-12-21 with release v0.2.1 (`7393deb`): the command, as the README gives it, fetched the script from `releases/latest` and installed hub 0.2.1 in the private case, and its printed password signed in. | 2026-12-20 | `18b3c6c` |
| S13-A3 | On a Raspberry Pi with 64-bit Raspberry Pi OS and Tailscale: install on the home network address, open the hub from another device, reboot the Pi and open it again without a command. Then `docker compose down` in its directory, remove the directory, install on the Tailscale address and repeat: the hub bound to the Tailscale address answers after the reboot too. | Pass: the script was built from this commit with `tools/release assets` for hub 0.2.0 and piped into `sh` in a terminal. The hub on the home network address and then the one on the Tailscale address opened from another device, and again after a reboot with no command. After the second reboot the Tailscale address was up before Docker started the hub, which started on the first try. Not checked: a Tailscale address that comes up after Docker. | 2026-12-21 | `d7b9d05` |
