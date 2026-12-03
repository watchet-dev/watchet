FROM debian:12-slim
RUN apt-get update \
    && apt-get install -y --no-install-recommends systemd-sysv curl ca-certificates \
    && rm -rf /var/lib/apt/lists/*
STOPSIGNAL SIGRTMIN+3
CMD ["/sbin/init"]
