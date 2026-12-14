FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod .
COPY cmd ./cmd
RUN CGO_ENABLED=0 go build -o /signal ./cmd/signal

FROM alpine:3.22
COPY --from=builder /signal /usr/local/bin/signal
USER nobody
EXPOSE 8089
ENTRYPOINT ["/usr/local/bin/signal"]
