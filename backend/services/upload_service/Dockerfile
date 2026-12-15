FROM golang:1.26-alpine AS builder
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY cmd ./cmd
RUN CGO_ENABLED=0 go build -o /upload ./cmd/upload

FROM alpine:3.22
RUN mkdir /uploads && chown nobody:nobody /uploads
COPY --from=builder /upload /usr/local/bin/upload
ENV UPLOAD_ROOT=/uploads
USER nobody
EXPOSE 8088
ENTRYPOINT ["/usr/local/bin/upload"]
