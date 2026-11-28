# syntax=docker/dockerfile:1

# ---- build
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/api ./cmd/api

# ---- run: static binary on distroless (CA certificates included, no shell)
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /app
COPY --from=build /out/api /app/api
ENV NODE_ENV=production \
    PORT=3000 \
    UPLOADS_DIR=/tmp/uploads
EXPOSE 3000
USER nonroot:nonroot
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s CMD ["/app/api", "healthcheck"]
ENTRYPOINT ["/app/api"]
