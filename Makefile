SHELL := /bin/bash
.SHELLFLAGS := -eu -o pipefail -c
.DEFAULT_GOAL := build

VERSION ?= $(shell git describe --tags --dirty --always 2>/dev/null || echo dev)
LDFLAGS := -s -w -X main.version=$(VERSION)

BIN := bin
BINARIES := api worker admin
PG_PORT ?= 5432
DEV_DB_URL ?= postgres://mender_control:dev@localhost:$(PG_PORT)/mender_control?sslmode=disable
DATABASE_URL ?= $(DEV_DB_URL)
MIGRATIONS_DIR := migrations

# ---- Build ------------------------------------------------------------------

# Always invoke go build; Go's own build cache makes it cheap. The FORCE
# prerequisite ensures transitive changes (e.g. migrations embedded into the
# admin binary) reliably trigger a rebuild — file-based dependencies on
# cmd/%/main.go alone would miss them.
.PHONY: build FORCE build-frontend sync-spa
build: build-frontend $(addprefix $(BIN)/,$(BINARIES))

# Build the SPA bundle and copy it into internal/spa/dist so //go:embed
# picks it up at compile time. The two-step is unavoidable: go:embed
# only sees files inside the package directory, and we don't want
# frontend/dist on the Go module path.
build-frontend: sync-spa

sync-spa:
	cd frontend && pnpm install --frozen-lockfile && pnpm build
	rm -rf internal/spa/dist
	mkdir -p internal/spa/dist
	cp -R frontend/dist/. internal/spa/dist/
	# Keep the dir tracked by git via .gitkeep even though contents are
	# generated; .gitignore lets only .gitkeep through.
	touch internal/spa/dist/.gitkeep

$(BIN)/%: FORCE
	@mkdir -p $(BIN)
	CGO_ENABLED=0 go build -trimpath -ldflags="$(LDFLAGS)" -o $@ ./cmd/$*

FORCE:

# ---- Test -------------------------------------------------------------------

.PHONY: test test-int test-all test-frontend lint-frontend typecheck-frontend
test:
	go test -race -shuffle=on -count=1 -tags=test -timeout=20m ./...

test-int:
	go test -race -shuffle=on -count=1 -tags=integration -timeout=20m ./...

test-all: test test-int test-frontend

test-frontend:
	cd frontend && pnpm install --frozen-lockfile && pnpm test

lint-frontend:
	cd frontend && pnpm install --frozen-lockfile && pnpm lint

typecheck-frontend:
	cd frontend && pnpm install --frozen-lockfile && pnpm typecheck

# ---- Lint / vet / fmt -------------------------------------------------------

.PHONY: lint vet fmt
lint:
	golangci-lint run ./...

vet:
	go vet ./...

fmt:
	gofumpt -w .
	goimports -w .
	@command -v sqlfluff >/dev/null && sqlfluff format --dialect postgres $(MIGRATIONS_DIR) || echo "sqlfluff not installed; skipping SQL formatting"

# ---- Migrations -------------------------------------------------------------

.PHONY: migrate-up migrate-down migrate-new migrate-version
migrate-up:
	migrate -path $(MIGRATIONS_DIR) -database "$(DATABASE_URL)" up

migrate-down:
	migrate -path $(MIGRATIONS_DIR) -database "$(DATABASE_URL)" down $(N)

migrate-new:
	@test -n "$(NAME)" || (echo "usage: make migrate-new NAME=description" && exit 1)
	migrate create -ext sql -dir $(MIGRATIONS_DIR) -format 20060102150405 $(NAME)

migrate-version:
	migrate -path $(MIGRATIONS_DIR) -database "$(DATABASE_URL)" version

# ---- Code generation --------------------------------------------------------

.PHONY: sqlc oapi-gen
sqlc:
	sqlc generate

oapi-gen:
	@echo "oapi-gen wired up in slice 2 (per docs/planning/09-conventions.md §15)"

# ---- Dev environment --------------------------------------------------------

.PHONY: dev-up dev-down dev-nuke
dev-up:
	docker compose -f deploy/docker/dev-compose.yml up -d
	@echo "Postgres on port $(PG_PORT). Run 'make migrate-up' to apply schema."

# Stops the container but preserves the mc-dev-pgdata volume — the
# admin user, encrypted PAT, device cache, and audit log all
# survive. Use `make dev-nuke` for the destructive variant.
dev-down:
	docker compose -f deploy/docker/dev-compose.yml down

# Stops the container AND drops the volume. Use only when you want
# a fresh schema; you'll have to re-create the admin user and
# re-bootstrap the Mender PAT after this.
dev-nuke:
	docker compose -f deploy/docker/dev-compose.yml down -v

# ---- Dev services (api + worker) -------------------------------------------
#
# The api applies both schema and River migrations on startup; the
# worker exits if it starts before the River tables exist. So the
# correct startup order is api-then-worker, with a short wait for
# the api's /healthz to return 200. dev-services-up encodes that.
#
# Logs land in /tmp/mc-{api,worker}.log. Both processes detach into
# the background; use `make dev-services-down` to stop them cleanly.
# Env vars need to come from the caller's shell — the recipe doesn't
# carry secrets. See docs/PROGRESS.md "Quick start" for the recipe.

.PHONY: dev-services-up dev-services-down
dev-services-up:
	@./bin/api > /tmp/mc-api.log 2>&1 &
	@echo "api starting, waiting for /healthz..."
	@for i in $$(seq 1 40); do \
	  if curl -sf http://localhost:8080/healthz >/dev/null 2>&1; then \
	    echo "api up at :8080"; \
	    break; \
	  fi; \
	  sleep 0.25; \
	done
	@./bin/worker > /tmp/mc-worker.log 2>&1 &
	@echo "worker started; logs at /tmp/mc-{api,worker}.log"

dev-services-down:
	-@pkill -f 'bin/api$$'    || true
	-@pkill -f 'bin/worker$$' || true
	@sleep 1
	@echo "stopped"

# ---- CI aggregate -----------------------------------------------------------

.PHONY: ci
ci: lint vet test test-int lint-frontend typecheck-frontend test-frontend

# ---- Container images -------------------------------------------------------

.PHONY: image-api image-worker image-admin images
image-api:
	docker build -f deploy/docker/api.Dockerfile -t mender-control/api:$(VERSION) .

image-worker:
	docker build -f deploy/docker/worker.Dockerfile -t mender-control/worker:$(VERSION) .

image-admin:
	docker build -f deploy/docker/admin.Dockerfile -t mender-control/admin:$(VERSION) .

images: image-api image-worker image-admin

# ---- Evaluation bundle ------------------------------------------------------
#
# Produces a self-contained tarball an external evaluator can run with
# nothing but Docker installed. See deploy/eval/README.md for the
# evaluator-facing flow.

EVAL_BUNDLE_DIR := build/mender-control-eval
EVAL_BUNDLE_TARBALL := build/mender-control-eval-$(VERSION).tar.gz

.PHONY: eval-image eval-bundle eval-clean
eval-image: build-frontend
	docker build --platform linux/amd64 -f deploy/eval/Dockerfile \
	  --build-arg VERSION=$(VERSION) \
	  -t mender-control-eval:$(VERSION) \
	  -t mender-control-eval:latest .

eval-bundle: eval-image
	@rm -rf $(EVAL_BUNDLE_DIR) $(EVAL_BUNDLE_TARBALL)
	@mkdir -p $(EVAL_BUNDLE_DIR)
	docker save mender-control-eval:latest -o $(EVAL_BUNDLE_DIR)/image.tar
	cp deploy/eval/docker-compose.yml $(EVAL_BUNDLE_DIR)/docker-compose.yml
	cp deploy/eval/run.sh             $(EVAL_BUNDLE_DIR)/run.sh
	cp deploy/eval/README.md          $(EVAL_BUNDLE_DIR)/README.md
	chmod +x $(EVAL_BUNDLE_DIR)/run.sh
	tar -czf $(EVAL_BUNDLE_TARBALL) -C build mender-control-eval
	@echo
	@echo "==> $(EVAL_BUNDLE_TARBALL) ($$(du -h $(EVAL_BUNDLE_TARBALL) | cut -f1))"
	@echo "    Evaluator: tar xf <file>, cd mender-control-eval, ./run.sh"

eval-clean:
	rm -rf $(EVAL_BUNDLE_DIR) $(EVAL_BUNDLE_TARBALL)
	-docker image rm mender-control-eval:$(VERSION) mender-control-eval:latest 2>/dev/null || true

# ---- Cleaning ---------------------------------------------------------------

.PHONY: clean
clean:
	rm -rf $(BIN) coverage.out coverage.html
