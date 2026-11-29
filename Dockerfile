FROM --platform=$BUILDPLATFORM golang:1.27.4-alpine3.24 AS build

WORKDIR /src
COPY go.mod *.go ./

ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS:-linux} GOARCH=${TARGETARCH:-arm64} \
    go build -trimpath -ldflags="-s -w" -o /out/daikin-broadcast-relay .

FROM gcr.io/distroless/static-debian13

LABEL org.opencontainers.image.source="https://github.com/christophersjchow/daikin-broadcast-relay"
LABEL org.opencontainers.image.description="Go UDP broadcast relay with live interface refresh"

COPY --from=build /out/daikin-broadcast-relay /usr/local/bin/daikin-broadcast-relay
COPY LICENSE /usr/share/licenses/daikin-broadcast-relay/LICENSE

ENTRYPOINT ["/usr/local/bin/daikin-broadcast-relay"]
