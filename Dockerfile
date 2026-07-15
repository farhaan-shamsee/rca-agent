FROM golang:1.25.1-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /rca-agent .

FROM alpine:3.21

RUN apk add --no-cache git ca-certificates && \
    adduser -D -u 65532 nonroot

COPY --from=builder /rca-agent /rca-agent

USER nonroot
ENTRYPOINT ["/rca-agent"]
