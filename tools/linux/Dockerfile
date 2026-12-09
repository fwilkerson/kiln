# This image is the Linux that tools/linux/run runs a command on. It holds Go, and each program that kiln's tests
# run. It holds no claude, since each test scripts a stand-in for claude.
ARG GO_VERSION
FROM golang:${GO_VERSION} AS go

FROM ubuntu:24.04
# Ubuntu's own archive holds a git older than the one git.Check requires. The PPA of git's maintainers holds the newest.
RUN apt-get update \
 && apt-get install --yes --no-install-recommends ca-certificates gpg-agent software-properties-common \
 && add-apt-repository --yes ppa:git-core/ppa \
 && apt-get update \
 && apt-get install --yes --no-install-recommends git jq netcat-openbsd openssh-client zip zsh \
 && rm -rf /var/lib/apt/lists/*
COPY --from=go /usr/local/go /usr/local/go
# The tests run as dev, not root, since root bypasses the permission checks that some tests rely on.
RUN useradd --create-home dev
USER dev
# Docker gives a new volume the owner of the directory it is mounted on. So dev makes each directory that docker run
# mounts a volume on, and the working directory.
RUN mkdir -p /home/dev/go /home/dev/.cache /home/dev/kiln
ENV PATH=/usr/local/go/bin:/home/dev/go/bin:$PATH
WORKDIR /home/dev/kiln
