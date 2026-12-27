# syntax=docker/dockerfile:1
# Digests: golang:1.27-bookworm and gcr.io/distroless/static-debian13:nonroot index digests, 2026-12-05.
FROM --platform=$BUILDPLATFORM golang:1.27-bookworm@sha256:d545147393d9f53226bb60624f0f53a6173493c9d3eb456ec800e15b9152036e AS build
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/kernelward ./cmd/kernelward

FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
ARG VERSION=dev
LABEL org.opencontainers.image.title="kernelward" \
      org.opencontainers.image.description="MCP server for Cilium Tetragon" \
      org.opencontainers.image.source="https://github.com/calghar/kernelward" \
      org.opencontainers.image.licenses="Apache-2.0" \
      org.opencontainers.image.version="${VERSION}" \
      io.modelcontextprotocol.server.name="io.github.calghar/kernelward"
COPY --from=build /out/kernelward /kernelward
USER 65532:65532
EXPOSE 8080
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 CMD ["/kernelward","healthcheck"]
ENTRYPOINT ["/kernelward"]
CMD ["serve","--transport","http","--listen",":8080"]
