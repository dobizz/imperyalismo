# syntax=docker/dockerfile:1

# Build on the machine's own platform and cross-compile, which avoids slow emulation.
FROM --platform=$BUILDPLATFORM golang:1.26.12-alpine3.25@sha256:4d2cf55d41880773be5cf6ad35fbdd53d3555d44e476a7892594482eac973bbe AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
ARG TARGETOS TARGETARCH
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
	CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
	go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/gameserver ./cmd/migrate

# Has CA certificates and time zones, but no shell or package manager.
FROM gcr.io/distroless/static-debian13:nonroot@sha256:8ce6dd87e9823c5b48dcfb2c8604714ccb351ce59607327bcc4957448da279b5
COPY --from=build /out/gameserver /out/migrate /
# The game data is outside this directory, so the build gets it as a context of its own. See `make image`.
COPY --from=content . /content
# Metrics keep their default address, 127.0.0.1:9464, so nothing outside the
# container can read them. Set METRICS_ADDR to let a private network scrape them.
ENV HTTP_ADDR=0.0.0.0:8080 CONTENT_DIR=/content
EXPOSE 8080
# Numeric, so an orchestrator can check that it is not root.
USER 65532:65532
# To migrate the database, run the same image with `--entrypoint /migrate` and
# the argument `up`. Both programs read DATABASE_URL.
ENTRYPOINT ["/gameserver"]
