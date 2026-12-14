# Builds the api, worker and migrate binaries into one small image.
# docker compose picks the binary with `command`.
FROM golang:1.26-alpine AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/ ./cmd/...

FROM alpine:3.22
RUN apk add --no-cache ca-certificates tzdata && adduser -D -u 10001 app \
    && mkdir -p /data/files && chown -R app:app /data
COPY --from=build /out/ /app/
USER app
ENV TZ=Africa/Lusaka
# Product photos. Mount a volume here and include it in backups.
ENV FILE_STORAGE_DIR=/data/files
EXPOSE 8080
CMD ["/app/api"]
