# CI overrides this build-argument default (see .github/workflows/docker-image.yml).
ARG GO_VERSION=1.27.3

FROM --platform=$BUILDPLATFORM golang:${GO_VERSION}-alpine AS go-builder
ARG VERSION
ARG TARGETARCH
ARG TARGETVARIANT

RUN apk add ca-certificates

WORKDIR /app
COPY . /app

ENV CGO_ENABLED=0
ENV GOOS=linux

RUN GOARCH=$TARGETARCH GOARM=${TARGETVARIANT#v} ./build.sh

FROM scratch
COPY --from=go-builder /app/go-victron-cli                /go-victron-cli
COPY --from=go-builder /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/ca-certificates.crt

ENTRYPOINT ["/go-victron-cli"]
