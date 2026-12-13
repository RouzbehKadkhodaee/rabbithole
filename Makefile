VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

# VPS deployment target (see README → Deployment). The blog runs as
# systemd's myblog.service from this directory.
SERVER  ?= uk2
APP_DIR ?= /home/rouzbeh/My Blog
DB      ?= blog
HEALTHZ ?= https://rouzbeh.blog/healthz

.PHONY: all build build-linux test vet lint e2e migrate deploy rollback clean

all: build

## build: native development build
build:
	go build -trimpath -ldflags "$(LDFLAGS)" -o myblog ./cmd/web

## build-linux: cross-compiled release binary for the VPS
build-linux:
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$(LDFLAGS)" -o myblog ./cmd/web

## test: unit + integration tests (set BLOG_TEST_DSN to run the DB-backed ones)
## -p 1: packages share one test database, so they must not run in parallel
test:
	go test -p 1 ./...

## vet: static analysis
vet:
	go vet ./...

## lint: JavaScript linting (eslint)
lint:
	npx eslint ui/static/js

## e2e: Playwright browser suites (server must be running on :4000)
e2e:
	node e2e/make-fixture.mjs
	cd e2e && node smoke.mjs && node editor.mjs && node media.mjs && node flow.mjs && node resp.mjs && node features.mjs && node improvements.mjs && node reading.mjs && node search.mjs && node commonplace.mjs

## migrate: apply pending schema files from internal/schema
migrate:
	go run ./cmd/web -migrate

## deploy: build for linux, ship the binary, migrate, restart, health-check
## Migrations run through scripts/deploy-migrations.sh with a privileged
## MySQL user, because the app's DB user has no DDL rights on the server.
deploy: build-linux
	scp myblog $(SERVER):'$(APP_DIR)/myblog.new'
	./scripts/deploy-migrations.sh $(SERVER) $(DB)
	ssh $(SERVER) 'set -e; cd "$(APP_DIR)" && mv myblog myblog.old && mv myblog.new myblog && sudo systemctl restart myblog'
	@echo "waiting for health check…"
	@curl -sf --retry 6 --retry-delay 3 --retry-all-errors $(HEALTHZ) && echo " — deploy OK (version $(VERSION))" || \
		echo " — health check FAILED; inspect with: ssh $(SERVER) journalctl -u myblog -n 50"

## rollback: put the previous binary back in place
rollback:
	ssh $(SERVER) 'cd "$(APP_DIR)" && mv myblog myblog.broken && mv myblog.old myblog && sudo systemctl restart myblog'
	@curl -sf --retry 4 --retry-delay 3 $(HEALTHZ) && echo " — rollback OK" || echo " — health check FAILED after rollback"

## clean: remove build artifacts
clean:
	rm -f myblog myblog.broken