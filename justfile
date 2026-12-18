set dotenv-load := true

default:
    @just --list

# Install the frontend dependencies
install:
    pnpm install --frozen-lockfile

# App server and Vite dev server, restarting on changes
dev:
    pnpm dev

# Format the Go and frontend code
fmt:
    gofmt -w .
    pnpm check:fix

# Everything: format, lint, tests and type checks
check:
    test -z "$(gofmt -l .)"
    go vet ./...
    go test ./...
    pnpm check
    pnpm types:check
    pnpm test

# Build the frontend assets and the binary
build: install
    pnpm build
    go build -o golinks .

# Build the container image
image:
    docker build -t golinks:local --build-arg VCS_REF=$(git rev-parse HEAD) .

# Run the image the way it is deployed and check it end to end
smoke: image
    bash scripts/container-smoke.sh golinks:local
