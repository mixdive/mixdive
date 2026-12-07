# Mixdive — one image: the Go server (ingest, console API, processing) and
# the embedded React web app. The same image runs everywhere: a VM, a laptop,
# a server that only gets CPU while it answers a request. Something must
# call POST /api/tick once a minute (compose.yaml's clock service, a Cloud
# Scheduler job, a cron line).
#
# MongoDB is NOT bundled: point MONGODB_URI at your own (compose.yaml starts
# one for local/VM installs). The entrypoint handles SIGTERM itself (graceful
# HTTP shutdown; the requests in flight finish), so no init shim is needed.

# The two build stages run on the machine doing the building and never on
# the target architecture: the web app is architecture-independent, and the
# Go binary is cross-compiled (CGO is off). A multi-architecture image
# therefore needs no emulation, which is why `docker buildx build
# --platform linux/amd64,linux/arm64` takes about as long as one image.
#
# BuildKit sets BUILDPLATFORM. Docker's legacy builder, which Cloud Build's
# docker step and Cloud Run's "deploy from a repository" use unless
# DOCKER_BUILDKIT=1 is set, leaves it empty, and an empty --platform stops
# the build ("failed to parse platform"). The fallback is linux/amd64, the
# machines those builds run on.
#
# --- Stage 1: build the web application ---
FROM --platform=${BUILDPLATFORM:-linux/amd64} node:22-alpine AS webbuild
WORKDIR /src/web
COPY web/package.json web/package-lock.json* ./
RUN npm ci || npm install
COPY web/ ./
RUN npm run build

# --- Stage 2: build the Go binary (web app embedded) ---
FROM --platform=${BUILDPLATFORM:-linux/amd64} golang:1.27-alpine AS gobuild
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
COPY --from=webbuild /src/web/dist ./web/dist
# COMMIT is the revision Settings → Storage and /health report beside the
# version — pass the commit SHA (`--build-arg COMMIT=$(git rev-parse HEAD)`). The build context carries no .git, so
# without it the binary reports its version with the build "dev". The
# version itself is config.Version, compiled in.
ARG COMMIT=""
# Set by buildx; empty on a plain `docker build`, where Go's own defaults
# then produce a binary for this machine.
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} go build -trimpath \
    -ldflags="-s -w -X github.com/mixdive/mixdive/config.Commit=${COMMIT}" \
    -o /mixdive .

# --- Stage 3: minimal runtime, non-root ---
FROM gcr.io/distroless/static-debian12:nonroot

# Image metadata, in the OCI names that tooling actually reads: Docker
# Desktop, `docker inspect`, Docker Scout, and update bots like Renovate and
# Watchtower. The version and the commit change with every build, so the
# release workflow passes them as --label and config.Version stays the only
# place the product version is written down.
LABEL org.opencontainers.image.title="Mixdive" \
      org.opencontainers.image.description="Self-hosted product and web analytics. Send an event, get its report screen. One container and a MongoDB." \
      org.opencontainers.image.vendor="Mixdive" \
      org.opencontainers.image.url="https://mixdive.com" \
      org.opencontainers.image.documentation="https://docs.mixdive.com" \
      org.opencontainers.image.source="https://github.com/mixdive/mixdive" \
      org.opencontainers.image.licenses="AGPL-3.0-only"

COPY --from=gobuild /mixdive /mixdive
USER nonroot:nonroot
ENV PORT=8080
EXPOSE 8080
ENTRYPOINT ["/mixdive"]
