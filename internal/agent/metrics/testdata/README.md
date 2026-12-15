# Collector fixtures

The numbered directories contain two consecutive readings. The `pi5` tree
was captured on a Raspberry Pi 5 with unrelated mount rows removed, mount
sources anonymized, and container IDs replaced with fixture IDs. Capture
files retain only the fields and devices relevant to the collectors.
The Pi exposes per-container CPU counters and has no per-container memory
counters available in these cgroups.

The `amd64` tree is synthetic. It uses the kernel's documented procfs,
sysfs, and cgroup v2 formats to model an eight-core Debian server with
NVMe, device mapper, SATA, ext4, overlay, and two systemd container scopes.
The counters advance by known amounts. The `hostproc` test exercises the
collectors against a real amd64 Linux kernel in CI.
