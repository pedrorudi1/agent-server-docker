# syntax=docker/dockerfile:1
#
# Unofficial Docker packaging of the T3 Code headless server
# (https://github.com/pingdotgg/t3code, MIT). This image does NOT modify the
# official release: it downloads the upstream release archive for T3_VERSION,
# verifies its SHA-256 checksum and runs `t3 serve` on port 3773.
#
# The base image is Debian (glibc) on purpose: the upstream Linux builds are
# dynamically linked against glibc and do not run on Alpine/musl.

ARG T3_VERSION=0.1.17

FROM debian:trixie-slim

# Needed for `pipefail` in the checksum pipeline below.
SHELL ["/bin/bash", "-o", "pipefail", "-c"]

ARG T3_VERSION
ARG TARGETARCH

LABEL org.opencontainers.image.title="agent-server-docker" \
      org.opencontainers.image.description="Unofficial Docker image for the T3 Code headless server (unmodified official release)." \
      org.opencontainers.image.source="https://github.com/pedrorudi1/agent-server-docker" \
      org.opencontainers.image.version="${T3_VERSION}" \
      org.opencontainers.image.licenses="MIT"

ENV DEBIAN_FRONTEND=noninteractive \
    HOME=/data \
    T3CODE_HOME=/data \
    T3CODE_HOST=0.0.0.0 \
    T3CODE_PORT=3773 \
    T3CODE_NO_BROWSER=1 \
    SHELL=/bin/bash \
    PATH=/data/.local/bin:/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin

# bash, curl and git are needed by the server and by agents (git worktrees).
# curl, bash, zstd and jq are what Anthropic's Claude Code installer expects.
# hadolint ignore=DL3008
RUN apt-get update \
    && apt-get install -y --no-install-recommends \
        bash \
        ca-certificates \
        curl \
        git \
        gosu \
        jq \
        openssh-client \
        procps \
        tini \
        unzip \
        zstd \
    && rm -rf /var/lib/apt/lists/*

# Download the official release archive (linux-x64 / linux-arm64) and verify it.
WORKDIR /tmp
RUN set -eux; \
    case "${TARGETARCH:-amd64}" in \
        amd64) arch="x64" ;; \
        arm64) arch="arm64" ;; \
        *) echo "unsupported architecture: ${TARGETARCH}" >&2; exit 1 ;; \
    esac; \
    base="https://github.com/pingdotgg/t3code/releases/download/v${T3_VERSION}"; \
    archive="t3-${T3_VERSION}-linux-${arch}.tar.gz"; \
    curl -fsSL --retry 3 -O "${base}/${archive}"; \
    curl -fsSL --retry 3 -O "${base}/SHA256SUMS"; \
    grep -E "[[:space:]]\*?${archive}$" SHA256SUMS | sha256sum -c -; \
    mkdir -p /opt/t3; \
    tar -xzf "${archive}" --strip-components=1 -C /opt/t3; \
    rm -f "${archive}" SHA256SUMS; \
    ln -s /opt/t3/t3 /usr/local/bin/t3; \
    t3 --version

# Non-root user. /data is the volume: database, agent logins, projects and
# tools installed by the user (including Claude Code) live there.
RUN groupadd --gid 1000 t3 \
    && useradd --uid 1000 --gid 1000 --home-dir /data --shell /bin/bash --no-create-home t3 \
    && mkdir -p /data/projects /data/.local/bin \
    && chown -R t3:t3 /data

COPY docker-entrypoint.sh /usr/local/bin/docker-entrypoint.sh
COPY bin/install-claude-code /usr/local/bin/install-claude-code
COPY bin/t3-pair-link /usr/local/bin/t3-pair-link
RUN chmod +x /usr/local/bin/docker-entrypoint.sh \
             /usr/local/bin/install-claude-code \
             /usr/local/bin/t3-pair-link

# The entrypoint starts as root, fixes volume ownership if needed and drops to
# user t3 (uid 1000) via gosu.
WORKDIR /data
VOLUME ["/data"]
EXPOSE 3773

# Shell form so ${T3CODE_PORT} is expanded at runtime.
# hadolint ignore=DL3025
HEALTHCHECK --interval=30s --timeout=5s --start-period=25s --retries=3 \
    CMD curl -fsS "http://127.0.0.1:${T3CODE_PORT}/" >/dev/null || exit 1

# tini reaps the agent processes T3 Code spawns and forwards signals.
ENTRYPOINT ["/usr/bin/tini", "--", "/usr/local/bin/docker-entrypoint.sh"]
CMD ["t3", "serve"]
