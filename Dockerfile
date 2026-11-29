# syntax=docker.io/docker/dockerfile:1
ARG GOLANG_IMAGE=docker.io/library/golang:alpine
ARG NATS_IMAGE=docker.io/library/nats:2.15-scratch

FROM --platform=$BUILDPLATFORM ${GOLANG_IMAGE} AS entrypoint

ARG TARGETARCH

WORKDIR /src
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY entrypoint ./entrypoint
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOARCH=$TARGETARCH go build -trimpath -ldflags='-s -w' -o /out/nats-entrypoint ./entrypoint

FROM ${NATS_IMAGE} AS upstream

FROM scratch AS base

COPY --from=upstream --exclude=usr/local/bin/docker-entrypoint.sh / /
COPY --from=entrypoint /out/nats-entrypoint /usr/local/bin/nats-entrypoint

ENV PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin:/

WORKDIR /
HEALTHCHECK --interval=10s --timeout=5s --start-period=60s --start-interval=1s \
    CMD ["/usr/local/bin/nats-entrypoint", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/nats-entrypoint"]

ARG BUILD_DATE
ARG NATS_VERSION
ARG VCS_REF

LABEL org.label-schema.vcs-url="https://github.com/panascais-docker/nats.git" \
    org.label-schema.build-date=$BUILD_DATE \
    org.label-schema.vcs-ref=$VCS_REF \
    org.label-schema.name="NATS Image" \
    org.label-schema.description="Panascais NATS Image" \
    org.label-schema.vendor="Panascais ehf." \
    org.label-schema.schema-version="1.0.0" \
    org.opencontainers.image.created=$BUILD_DATE \
    org.opencontainers.image.revision=$VCS_REF \
    org.opencontainers.image.version=$NATS_VERSION \
    org.opencontainers.image.title="NATS Image" \
    org.opencontainers.image.description="Panascais NATS Image" \
    org.opencontainers.image.url=https://nats.io \
    org.opencontainers.image.documentation="https://github.com/panascais-docker/nats" \
    org.opencontainers.image.vendor="Panascais ehf." \
    org.opencontainers.image.licenses=Apache-2.0 \
    org.opencontainers.image.source="https://github.com/panascais-docker/nats" \
    maintainer="Panascais Open Source <oss@panascais.net>"

FROM base AS cluster

EXPOSE 4222 4223 4224 8222
ENTRYPOINT ["/usr/local/bin/nats-entrypoint", "cluster"]

FROM base AS gateway

EXPOSE 4222 4223 4224 8222
ENTRYPOINT ["/usr/local/bin/nats-entrypoint", "gateway"]

# last, so a plain build is the standalone image
FROM base AS standalone

EXPOSE 4222 6222 8222
