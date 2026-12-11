# syntax=docker/dockerfile:1

# Build from the repo root, which is the build context:
#   docker build -f docker/Dockerfile -t back_end_core .
# The ignore file for that context is docker/Dockerfile.dockerignore (next to this file).

# --- Build stage: full Go toolchain, thrown away after the build ---
FROM golang:1.27-alpine AS build
WORKDIR /src

# Copy only go.mod/go.sum first: this layer (the module download) stays cached
# until dependencies change, so code edits rebuild in seconds.
COPY go.mod go.sum ./
RUN go mod download

COPY . .
# CGO_ENABLED=0 → a static binary that runs on an image with no C library.
# -trimpath drops local paths from the binary; -s -w strips debug info (smaller image).
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api \
 && CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/worker ./cmd/worker \
 && mkdir -p /out/data/files

# --- Runtime stage: only the binaries ---
# distroless/static has CA certificates (for PG_SSLMODE=require) but no shell or
# package manager, so there is almost nothing to attack. :nonroot runs as UID 65532.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/api /api
COPY --from=build /out/worker /worker
# The file storage folder must belong to the nonroot user: a named volume mounted
# here copies this ownership the first time it is created.
COPY --from=build --chown=65532:65532 /out/data /data
ENV STORAGE_LOCAL_DIR=/data/files
EXPOSE 8765
# The api by default; the worker service overrides it with ["/worker"].
ENTRYPOINT ["/api"]
