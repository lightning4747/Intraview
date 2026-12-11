# syntax=docker/dockerfile:1

FROM golang:1.26-alpine AS builder

WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/intraview-api ./cmd/server

FROM gcr.io/distroless/static-debian12:nonroot

COPY --from=builder /out/intraview-api /usr/local/bin/intraview-api

EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/usr/local/bin/intraview-api"]
