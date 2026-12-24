# syntax=docker/dockerfile:1

# 1. The interface of both faces, on the machine that builds.
FROM --platform=$BUILDPLATFORM node:25-alpine AS web
WORKDIR /src/web
RUN corepack enable
COPY web/package.json web/pnpm-lock.yaml web/pnpm-workspace.yaml ./
RUN pnpm install --frozen-lockfile
COPY web/ ./
RUN pnpm build

# 2. The static program with the interface inside, compiled for the target.
FROM --platform=$BUILDPLATFORM golang:1.27-alpine AS build
ARG VERSION=docker
ARG TARGETOS
ARG TARGETARCH
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/dist ./web/dist
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags "-s -w -X main.version=${VERSION}" -o /portal ./cmd/portal
RUN mkdir -p /data && chown 65532:65532 /data

# 3. Runtime: no shell, no package manager, not root.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /portal /portal
COPY --from=build --chown=65532:65532 /data /data
COPY LICENSE /licenses/LICENSE
COPY web/src/shared/fonts/OFL.txt /licenses/Lato-OFL.txt
USER 65532:65532
ENV PORTAL_LISTEN=0.0.0.0:8080 PORTAL_DATA_DIR=/data
EXPOSE 8080 8443
ENTRYPOINT ["/portal"]
