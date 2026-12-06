# Run under systemd

This guide runs the kernelward binary as a hardened systemd service next to a Tetragon package install. The unit file is [`deploy/systemd/kernelward.service`](../../../deploy/systemd/kernelward.service).

## Before you start

- Tetragon from the package, running as `tetragon.service`, with its socket at `/var/run/tetragon/tetragon.sock`.
- The kernelward binary at `/usr/local/bin/kernelward`. [Install](../install.md#release-binary) shows how to get it.

## 1. Write the config

```bash
sudo mkdir -p /etc/kernelward
sudo cp deploy/config.example.yaml /etc/kernelward/config.yaml
```

Edit `/etc/kernelward/config.yaml`:

```yaml
server:
  listen: 127.0.0.1:8080
  auth:
    tokens_file: /run/credentials/kernelward.service/tokens
```

The unit starts `kernelward serve --config /etc/kernelward/config.yaml --transport http`. The flag overrides `server.transport` in the file, because stdio would read end of input from systemd and exit.

## 2. Write the tokens

```bash
openssl rand -hex 32 | sudo tee /etc/kernelward/tokens > /dev/null
sudo chmod 0600 /etc/kernelward/tokens
```

systemd passes this file to the service through `LoadCredential=`, so the service user never reads `/etc/kernelward` directly.

## 3. Check the socket group

The unit adds the service to the group `tetragon` through `SupplementaryGroups=tetragon`. Check which group owns the socket:

```bash
stat -c '%G %a' /var/run/tetragon/tetragon.sock
```

If the group is not `tetragon`, change `SupplementaryGroups=` in the unit to match. The socket mode must let that group connect.

## 4. Install and start

```bash
sudo cp deploy/systemd/kernelward.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now kernelward
systemctl status kernelward
curl -s http://127.0.0.1:8080/readyz
```

`readyz` answers `OK` once the stream to Tetragon is open and the agent has answered. Logs go to the journal:

```bash
journalctl -u kernelward -f
```

## 5. Audit the sandbox

```bash
systemd-analyze security kernelward.service
```

The unit runs with `DynamicUser=yes`, no capabilities, a read-only system, private `/tmp` and devices, and the `@system-service` system call filter. Remote clients reach it through a TLS reverse proxy on the host.
