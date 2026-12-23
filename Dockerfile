# syntax=docker/dockerfile:1
FROM golang:1.27.5 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download && go mod verify
COPY cmd/ cmd/
COPY internal/ internal/
COPY docs/ docs/
ARG VERSION=dev
ENV CGO_ENABLED=0
RUN --mount=type=cache,target=/root/.cache/go-build \
    go build -trimpath -ldflags="-s -w -X api.codepop.co.rs/internal/server.version=${VERSION}" -o /out/ ./cmd/...

FROM scratch
WORKDIR /app
ENV GO_API_HOME=/app GO_API_ENV=production GO_API_AUTO_MIGRATE=false
COPY --from=build /etc/ssl/certs/ca-certificates.crt /etc/ssl/certs/
COPY --from=build /out/ /app/
COPY migrations/ /app/migrations/
COPY LICENSE /app/LICENSE
USER 65532:65532
EXPOSE 4000
HEALTHCHECK --interval=15s --timeout=4s --start-period=5s --retries=3 CMD ["/app/probe"]
ENTRYPOINT ["/app/api"]
