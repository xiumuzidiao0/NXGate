# Stage 1: Native cross-compilation on the build host (avoids slow QEMU Go builds)
FROM --platform=$BUILDPLATFORM golang:1.26.11-alpine AS builder

ARG TARGETOS=linux
ARG TARGETARCH

WORKDIR /src
ENV GOTOOLCHAIN=auto

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /bin/nxgate ./cmd/nxgate

# Stage 2: Minimal runtime image (<25MB)
FROM alpine:3.20

RUN apk add --no-cache ca-certificates tzdata

WORKDIR /app
COPY --from=builder /bin/nxgate /app/nxgate

ENV DATA_DIR=/app/data \
    GOGC=50 \
    GOMEMLIMIT=96MiB \
    UI_HOST=0.0.0.0 \
    UI_PORT=8787 \
    LOCAL_PROXY_HOST=0.0.0.0 \
    LOCAL_PROXY_PORT=7928

EXPOSE 8787 7928

ENTRYPOINT ["/app/nxgate"]
