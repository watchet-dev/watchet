# One-command hub install

## Manual checks

| ID | Steps | Result | Date | Commit |
| --- | --- | --- | --- | --- |
| S13-A2 | On a VPS with a domain pointing to it, Docker and the Compose plugin: run `curl -fsSL https://github.com/watchet-dev/watchet/releases/latest/download/install-hub.sh \| sh`, choose the domain, enter an admin. The script reaches `https://<domain>/api/watchet/health`; sign in with the printed password from another machine; the certificate is a real one. Run the script again on the same directory: it reports the hub and changes nothing. | | | |
| S13-A3 | On a Raspberry Pi with 64-bit Raspberry Pi OS and Tailscale: install on the home network address, open the hub from another device, reboot the Pi and open it again without a command. Then `docker compose down` in its directory, remove the directory, install on the Tailscale address and repeat: the hub bound to the Tailscale address answers after the reboot too. | | | |
