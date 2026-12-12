# syntax=docker/dockerfile:1
FROM --platform=$BUILDPLATFORM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
ARG VERSION=dev
ARG TARGETOS TARGETARCH
RUN CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" -o /out/usr/local/bin/gozar ./cmd/gozar \
 && mkdir -p /out/etc/gozar /out/var/lib/gozar/certs

FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build --chown=65532:65532 /out/ /
ENV GOZAR_CONFIG=/etc/gozar/gozar.yaml
VOLUME ["/etc/gozar", "/var/lib/gozar"]
EXPOSE 80 443 8080
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/gozar"]
CMD ["run"]
