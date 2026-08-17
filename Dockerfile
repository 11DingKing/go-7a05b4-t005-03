# syntax=docker/dockerfile:1
# Build stage: compile a static binary using the Go 1.26 toolchain.
FROM golang:1.26 AS builder
ARG TARGETOS=linux
ARG TARGETARCH=amd64
WORKDIR /src
COPY go.mod ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w" -o /out/gold-tradein ./cmd/gold-tradein

# Runtime stage: only the executable, no shell, no source.
FROM scratch
COPY --from=builder /out/gold-tradein /gold-tradein
ENTRYPOINT ["/gold-tradein"]
