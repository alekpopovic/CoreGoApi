FROM golang:1.22.4

WORKDIR /app

COPY . .

RUN \
  go mod tidy && \
  go mod verify && \
  go mod vendor && \
  go build -ldflags="-s" -o=./bin/api ./cmd/api && \
  GOOS=linux GOARCH=amd64 go build -ldflags="-s" -o=./bin/linux_amd64/api ./cmd/api


CMD ["./bin/linux_amd64/api"]