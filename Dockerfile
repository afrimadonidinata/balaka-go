FROM golang:1.27.5-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
COPY internal ./internal
COPY schema ./schema
ARG VERSION=dev
ARG REVISION=local
RUN CGO_ENABLED=0 go build -mod=readonly -trimpath -tags timetzdata \
    -ldflags "-X main.tag=${VERSION} -X main.commit=${REVISION}" \
    -o /balaka ./cmd/balaka

FROM alpine:3.23
COPY LICENSE internal/web/RegionalDigits.LICENSE /usr/share/licenses/balaka-go/
COPY --from=build /balaka /usr/local/bin/balaka
RUN mkdir /uploads && chown 10001:10001 /uploads
USER 10001:10001
ENV APP_LISTEN_ADDR=:10000 APP_UPLOAD_DIR=/uploads
EXPOSE 10000
ENTRYPOINT ["/usr/local/bin/balaka"]
