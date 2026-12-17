# syntax=docker/dockerfile:1

FROM golang:1.27 AS builder

WORKDIR /src/server
COPY server/go.mod server/go.sum ./
RUN go mod download

COPY server/*.go ./
RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -o /pb/pocketbase . \
    && mkdir -p /pb/pb_data

FROM gcr.io/distroless/static-debian12

WORKDIR /pb
COPY --from=builder /pb/pocketbase /pb/pocketbase
COPY --from=builder /pb/pb_data /pb/pb_data
COPY server/pb_migrations /pb/pb_migrations
COPY server/pb_hooks /pb/pb_hooks
COPY VERSION /pb/COTE_VERSION
COPY dashboard/index.html /pb/pb_public/index.html
COPY dashboard/app.js /pb/pb_public/app.js
COPY dashboard/board.js /pb/pb_public/board.js
COPY dashboard/crypto.js /pb/pb_public/crypto.js
COPY dashboard/style.css /pb/pb_public/style.css
COPY dashboard/logo.svg /pb/pb_public/logo.svg
COPY dashboard/favicon.svg /pb/pb_public/favicon.svg
COPY dashboard/manifest.webmanifest /pb/pb_public/manifest.webmanifest
COPY dashboard/sw.js /pb/pb_public/sw.js
COPY dashboard/apple-touch-icon.png /pb/pb_public/apple-touch-icon.png
COPY dashboard/icon-192.png /pb/pb_public/icon-192.png
COPY dashboard/icon-512.png /pb/pb_public/icon-512.png
COPY dashboard/vendor /pb/pb_public/vendor

EXPOSE 8080

ENTRYPOINT ["/pb/pocketbase"]
CMD ["serve", "--http", "0.0.0.0:8080", "--dir", "/pb/pb_data", "--migrationsDir", "/pb/pb_migrations", "--hooksDir", "/pb/pb_hooks", "--publicDir", "/pb/pb_public"]
