# The frontend is the same on every platform, so it is built once, on the build machine.
FROM --platform=$BUILDPLATFORM node:26.10.0-bookworm-slim@sha256:3ffc19ea878019d9e9ae8971732ad4a03cda44f167107173174b60ed7c65bed3 AS frontend
WORKDIR /src
RUN npm install --global pnpm@10.28.0
COPY package.json pnpm-lock.yaml ./
RUN pnpm install --frozen-lockfile
COPY vite.config.ts tsconfig.json ./
COPY resources/ ./resources/
# The build also writes preferences.html beside the assets, which the page includes.
RUN pnpm build && test -s public/build/manifest.json && test -s public/build/preferences.html

FROM --platform=$BUILDPLATFORM golang:1.27.3-bookworm@sha256:dc0963f32053e4bc451d24d87e3892d42d01021b61f093e98eb95c0352bb84b0 AS build
WORKDIR /src
ENV CGO_ENABLED=0 GOTOOLCHAIN=local
COPY go.mod go.sum ./
RUN go mod download
COPY main.go ./
COPY bootstrap/ ./bootstrap/
COPY commands/ ./commands/
COPY database/ ./database/
COPY handlers/ ./handlers/
COPY internal/ ./internal/
# The views are compiled into the binary.
COPY resources/resources.go ./resources/
COPY resources/views/ ./resources/views/
COPY routes/ ./routes/
COPY services/ ./services/
ARG TARGETOS
ARG TARGETARCH
RUN GOOS=$TARGETOS GOARCH=$TARGETARCH go build -trimpath -ldflags="-s -w" -o /out/app/golinks . \
    && mkdir -p /out/data \
    && chmod 700 /out/data

FROM gcr.io/distroless/static-debian13:nonroot@sha256:e2e927ec666bae08560abb3c55d0659eceabb657f56b6782ab500a9fc7f555e3
COPY --from=build /out/app/ /app/
# The built frontend is read from /app/public at startup.
COPY --from=frontend /src/public/ /app/public/
COPY --from=build --chown=65532:65532 /out/data/ /data/
ARG VCS_REF
LABEL org.opencontainers.image.source="https://github.com/danielfrg/golinks" \
      org.opencontainers.image.revision=$VCS_REF \
      org.opencontainers.image.licenses="Apache-2.0"
# The links live in /data. The database URL has no parameters on purpose: the app's SQLite
# driver then keeps the rollback journal and full synchronous writes, which network storage
# needs. APP_KEY and APP_URL are set where the container runs.
ENV APP_NAME=Golinks \
    APP_ENV=production \
    APP_DEBUG=false \
    LOG_CHANNEL=stderr \
    APP_BASE_PATH=/app \
    SERVER_HOST=0.0.0.0 \
    SERVER_PORT=8080 \
    DATABASE_URL=sqlite:///data/database.sqlite \
    SESSION_DRIVER=cookie \
    CACHE_STORE=memory \
    QUEUE_CONNECTION=sync
WORKDIR /app
EXPOSE 8080
USER 65532:65532
ENTRYPOINT ["/app/golinks"]
# Migrations, then the server.
CMD ["start"]
