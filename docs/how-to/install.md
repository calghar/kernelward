# Install kernelward

kernelward ships as a release binary, a container image and a Helm chart. Pick the form that matches where Tetragon runs:

- Linux host with Tetragon from the package: the binary, [compose](deploy/compose.md) or [systemd](deploy/systemd.md).
- Kubernetes: the [Helm chart](deploy/helm.md).
- Workstation that talks to a remote cluster: the binary, started by the MCP client over stdio.

Tetragon itself is a separate install. kernelward v0.2.0 is built against Tetragon API v1.8.0, and gRPC TLS needs a Tetragon agent at v1.8.0 or later.

## Release binary

Releases carry `tar.gz` archives for Linux and macOS on amd64 and arm64. Replace `linux_amd64` with your platform.

```bash
VERSION=0.2.0
curl -LO https://github.com/calghar/kernelward/releases/download/v${VERSION}/kernelward_${VERSION}_linux_amd64.tar.gz
tar -xzf kernelward_${VERSION}_linux_amd64.tar.gz kernelward
sudo install -m 0755 kernelward /usr/local/bin/kernelward
kernelward version
```

The last command prints `0.2.0`.

## Go toolchain

```bash
go install github.com/calghar/kernelward/cmd/kernelward@v0.2.0
```

This needs Go 1.27 or later. A binary built this way prints `dev` for `kernelward version`, because `go install` sets no version.

## Container image

```bash
docker pull ghcr.io/calghar/kernelward:v0.2.0
docker run --rm ghcr.io/calghar/kernelward:v0.2.0 version
```

The image runs as uid 65532 and starts `serve --transport http --listen :8080` by default. That bind is not loopback, so the container refuses to start without a tokens file or `server.auth.disabled: true`. The [compose guide](deploy/compose.md) sets both up. In production, pin the image by its `sha256` digest.

## Helm chart

The chart renders with its defaults, but the pod exits at startup until two values are set:

- `auth.existingSecret`: a Secret with one bearer token per line. The chart binds `:8080`, which is not loopback. `auth.disabled: true` replaces it only behind a gateway that authenticates every request.
- `tetragon.tls.existingSecret`: a Secret with `tls.crt`, `tls.key` and `ca.crt` for mTLS to the Tetragon agents. `tetragon.allowInsecure: true` replaces it only on a test cluster.

Create both Secrets first, as the [Helm guide](deploy/helm.md) shows, then install:

```bash
helm install kernelward oci://ghcr.io/calghar/charts/kernelward --version 0.2.0 \
  --namespace kernelward \
  --set auth.existingSecret=kernelward-tokens \
  --set tetragon.tls.existingSecret=kernelward-tetragon-client \
  --set tetragon.tls.serverName=kernelward.tetragon-grpc.cilium.io
```

When a required value is missing, `helm install` prints it under `ACTION REQUIRED`.

## From source

```bash
git clone https://github.com/calghar/kernelward
cd kernelward
make build
./bin/kernelward version
```

`make build` writes `bin/kernelward`. It needs Go 1.27, and the `Makefile` downloads Go 1.27.4 when the local Go is older. `make image` builds the container image as `kernelward:dev`.

## Verify a release

The release signs `checksums.txt` with keyless cosign and attests every archive and image with GitHub build provenance. These checks need [cosign](https://docs.sigstore.dev/cosign/system_config/installation/) and the [GitHub CLI](https://cli.github.com/).

Check the checksums file and an archive:

```bash
curl -LO https://github.com/calghar/kernelward/releases/download/v${VERSION}/checksums.txt
curl -LO https://github.com/calghar/kernelward/releases/download/v${VERSION}/checksums.txt.sigstore.json
cosign verify-blob checksums.txt --bundle checksums.txt.sigstore.json \
  --certificate-identity "https://github.com/calghar/kernelward/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
sha256sum --ignore-missing -c checksums.txt
gh attestation verify kernelward_${VERSION}_linux_amd64.tar.gz --repo calghar/kernelward
```

Check the image and the chart:

```bash
cosign verify ghcr.io/calghar/kernelward:v${VERSION} \
  --certificate-identity "https://github.com/calghar/kernelward/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
gh attestation verify oci://ghcr.io/calghar/kernelward:v${VERSION} --repo calghar/kernelward
cosign verify ghcr.io/calghar/charts/kernelward:${VERSION} \
  --certificate-identity "https://github.com/calghar/kernelward/.github/workflows/release.yml@refs/tags/v${VERSION}" \
  --certificate-oidc-issuer https://token.actions.githubusercontent.com
```

On macOS, `shasum -a 256 --ignore-missing -c checksums.txt` replaces the `sha256sum` line. Each archive also has an SBOM in the release assets.

## Next

- Connect a client: [Claude Code](clients/claude-code.md), [Claude Desktop](clients/claude-desktop.md), [Cursor](clients/cursor.md), [VS Code](clients/vscode.md) or [LM Studio](clients/lm-studio.md).
- Try it end to end on a local cluster: the [kind tutorial](../tutorials/first-run-on-kind.md).
