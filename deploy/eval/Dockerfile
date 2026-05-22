# Evaluation bundle image. Single image, three roles selected by argv:
# `api`, `worker`, or `init`. Built once on the developer's machine,
# distributed as a docker-save tarball; the evaluator never runs `docker
# build`.
#
# Prerequisite: run `make build-frontend` on the host first so that
# internal/spa/dist/ is populated. The api binary embeds it at compile
# time via //go:embed.
FROM golang:1.25 AS builder
WORKDIR /src
COPY go.mod go.sum* ./
RUN go mod download
COPY . .
ARG VERSION=eval
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/mc-api ./cmd/api
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/mc-worker ./cmd/worker
RUN CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build \
    -trimpath -ldflags="-s -w -X main.version=${VERSION}" \
    -o /out/mc-admin ./cmd/admin

FROM alpine:3.20
RUN apk add --no-cache ca-certificates coreutils
COPY --from=builder /out/mc-api    /usr/local/bin/mc-api
COPY --from=builder /out/mc-worker /usr/local/bin/mc-worker
COPY --from=builder /out/mc-admin  /usr/local/bin/mc-admin
COPY deploy/eval/entrypoint.sh /entrypoint.sh
RUN chmod +x /entrypoint.sh
EXPOSE 8080
ENTRYPOINT ["/entrypoint.sh"]
CMD ["api"]
