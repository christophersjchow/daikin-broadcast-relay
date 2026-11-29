FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine3.24 AS build

WORKDIR /src
COPY go.mod *.go ./

ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-arm64} \
    go build -trimpath -ldflags="-s -w" -o /out/udp-broadcast-relay-redux .

FROM alpine:3.24

LABEL org.opencontainers.image.source="https://github.com/christophersjchow/daikin-broadcast-relay"
LABEL org.opencontainers.image.description="Go UDP broadcast relay with live interface refresh"

COPY --from=build /out/udp-broadcast-relay-redux /usr/local/bin/udp-broadcast-relay-redux
COPY LICENSE /usr/share/licenses/daikin-broadcast-relay/LICENSE

HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD ["/bin/sh", "-c", "kill -0 1"]

ENTRYPOINT ["/usr/local/bin/udp-broadcast-relay-redux"]
