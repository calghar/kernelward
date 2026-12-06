# Run with Docker Compose

This guide runs kernelward in a container on a Linux host where Tetragon runs from the package install. The container reads the agent's unix socket and serves `/mcp` on loopback. The file is [`deploy/compose/compose.yaml`](../../../deploy/compose/compose.yaml).

## Before you start

- Tetragon installed from the package, with its socket at `/var/run/tetragon/tetragon.sock`.
- Docker with the Compose plugin.
- A reverse proxy with TLS for any client that is not on this host.

## 1. Prepare the files

```bash
cd deploy/compose
cp ../config.example.yaml config.yaml
openssl rand -hex 32 | sudo install -D -m 0440 -o root -g 65532 /dev/stdin /etc/kernelward/tokens
```

The tokens file stays outside the repository. Compose mounts it into the container with its host owner and mode unchanged, and the container runs as uid and gid 65532. Owner `root`, group `65532` and mode `0440` let the container read the file and keep other host users out. A file with mode `0600` owned by your own user is unreadable in the container, and kernelward stops with `permission denied`. To keep the file elsewhere, set `KERNELWARD_TOKENS_FILE` to its path.

Edit `config.yaml` and set:

```yaml
server:
  auth:
    tokens_file: /run/secrets/kernelward_tokens
```

Keep `tetragon.targets` at the default unix socket. The compose file sets the transport to `http` and the listen address to `:8080` on the command line.

## 2. Give the container access to the socket

The container runs as uid 65532. Find the group that owns the socket and pass it in:

```bash
export TETRAGON_SOCKET_GID=$(stat -c %g /var/run/tetragon/tetragon.sock)
```

The socket mode must allow that group to connect. Check it with `stat /var/run/tetragon/tetragon.sock`.

## 3. Start it

```bash
docker compose up -d
docker compose ps
curl -s http://127.0.0.1:8080/readyz
```

`readyz` answers `OK` once the stream to Tetragon is open and the agent has answered. The service is published on `127.0.0.1:8080` only.

## 4. Connect a client

A client on the same host uses `http://127.0.0.1:8080/mcp` with the header `Authorization: Bearer <token>`, where the token is one line of `/etc/kernelward/tokens`. For remote clients, put a TLS reverse proxy such as Caddy or nginx in front of port 8080 and give clients the `https://` URL.

## Pin the version

The compose file uses `ghcr.io/calghar/kernelward:${KERNELWARD_VERSION:-v1.0.0}`. Set `KERNELWARD_VERSION` to choose a release, or replace the tag with a digest once you have verified the image, as [install](../install.md#verify-a-release) describes.

## Hardening already in the file

kernelward runs read-only here, with all capabilities dropped, `no-new-privileges`, a 512 MB memory limit and a 256 process limit. The healthcheck runs `kernelward healthcheck` inside the image. The token file reaches the container as a Compose secret and never as an environment variable.
