FROM debian:13-slim
RUN apt-get update \
    && DEBIAN_FRONTEND=noninteractive apt-get install -y --no-install-recommends \
        postgresql-17 mariadb-server sqlite3 bzip2 ca-certificates \
    && rm -rf /var/lib/apt/lists/*
