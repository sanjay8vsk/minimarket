FROM mcr.microsoft.com/devcontainers/go:1-1.24-bookworm

# The base image contains a stale Yarn apt source whose missing signing key
# prevents Docker Dev Container features from installing their packages.
RUN for file in /etc/apt/sources.list.d/*; do \
      if [ -f "$file" ] && grep -q 'dl.yarnpkg.com/debian' "$file"; then \
        rm -f "$file"; \
      fi; \
    done

WORKDIR /workspaces/minimarket
