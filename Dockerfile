# syntax=docker/dockerfile:1

FROM golang:1.26.4-alpine AS builder

WORKDIR /src

COPY go.mod go.sum ./
RUN go mod download

COPY . .

ARG TARGETOS=linux
ARG TARGETARCH
ARG VERSION=dev

RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
    go build -trimpath -ldflags="-s -w -X github.com/t-l3/sh-gen/internal/generator.Version=${VERSION}" -o /out/sh-gen .

FROM scratch

LABEL org.opencontainers.image.source="https://github.com/t-l3/sh-gen" \
      org.opencontainers.image.description="Bash completion generator from @shgen source annotations" \
      org.opencontainers.image.licenses="MIT"

COPY --from=builder /out/sh-gen /sh-gen

ENTRYPOINT ["/sh-gen"]
