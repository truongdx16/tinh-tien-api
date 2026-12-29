.PHONY: deploy deploy-setup deploy-rollback deploy-status deploy-logs run stop db-up build test lint fmt fmt-check tidy docker-up docker-down docker-reset migrate migrate-status seed seed-demo run-demo import openapi-validate openapi-ui scalar-update openapi-gen-ts mobile-test

# Tự nạp biến từ .env (DB_DSN, JWT_SECRET, HTTP_ADDR, OWNER_*, ...) nếu có.
# Dùng `?=` để biến truyền trên dòng lệnh được ưu tiên: `HTTP_ADDR=:2190 make run`.
ifneq (,$(wildcard .env))
ENV_VARS := $(shell sed -n 's/^\([A-Za-z_][A-Za-z0-9_]*\)=.*/\1/p' .env)
$(foreach v,$(ENV_VARS),$(eval $(v) ?= $(shell sed -n 's/^$(v)=//p' .env)))
export $(ENV_VARS)
endif

run: db-up
	go run ./cmd/api

# Bật/chờ database trước khi chạy (xem scripts/db-up.sh). Bỏ qua: SKIP_DB_UP=1 make run
db-up:
	@bash scripts/db-up.sh

# Dừng API đang nghe cổng HTTP_ADDR (mặc định :2170).
stop:
	@port=$${HTTP_ADDR:-:2170}; port=$${port##*:}; \
	pids=$$(lsof -ti tcp:$$port -sTCP:LISTEN 2>/dev/null || true); \
	if [ -z "$$pids" ]; then echo "không có process nào nghe cổng $$port"; \
	else echo "dừng process $$pids trên cổng $$port"; kill $$pids; fi

# Nhập dữ liệu Firebase đã chuyển đổi: make import FILE=../tinh_tien/tools/tinh_tien_admin/export/go/import.sql
# Cần client `mysql`/`mariadb`, hoặc đặt DB_CONTAINER=<tên container> để chạy qua docker exec.
FILE ?= ../tinh_tien/tools/tinh_tien_admin/export/go/import.sql
DB_USER ?= root
DB_NAME ?= tinh_tien
import:
ifdef DB_CONTAINER
	docker exec -i $(DB_CONTAINER) mariadb -u$(DB_USER) -p$(DB_PASSWORD) $(DB_NAME) < $(FILE)
else
	mysql -h $(or $(DB_HOST),127.0.0.1) -P $(or $(DB_PORT),3306) -u$(DB_USER) -p$(DB_PASSWORD) $(DB_NAME) < $(FILE)
endif
	@echo "imported $(FILE) into $(DB_NAME)"

build:
	go build -o bin/api ./cmd/api
	go build -o bin/migrate ./cmd/migrate
	go build -o bin/seed ./cmd/seed

test:
	go test ./...

tidy:
	go mod tidy

lint:
	go vet ./...

# Định dạng code Go: goimports (thêm/xoá import, tách nhóm import của dự án)
# rồi gofumpt (gofmt chặt hơn). Phiên bản cố định, tự tải ở lần chạy đầu.
GOIMPORTS = go run golang.org/x/tools/cmd/goimports@v0.54.0 -local tinh-tien-api
GOFUMPT = go run mvdan.cc/gofumpt@v0.12.0
FMT_PATHS ?= cmd internal
fmt:
	$(GOIMPORTS) -w $(FMT_PATHS)
	$(GOFUMPT) -w $(FMT_PATHS)

# Chỉ liệt kê file chưa đúng định dạng, không sửa.
fmt-check:
	@files=$$({ $(GOIMPORTS) -l $(FMT_PATHS); $(GOFUMPT) -l $(FMT_PATHS); } | sort -u); \
	if [ -n "$$files" ]; then echo "$$files"; echo "=> chạy: make fmt"; exit 1; fi

docker-up:
	docker compose -f deployments/docker-compose.yml up -d --wait

docker-down:
	docker compose -f deployments/docker-compose.yml down

docker-reset:
	docker compose -f deployments/docker-compose.yml down -v

migrate: db-up
	go run ./cmd/migrate

migrate-status: db-up
	go run ./cmd/migrate -status

seed: db-up
	go run ./cmd/seed

# ---- Môi trường demo để thử API ----
# Database riêng (tinh_tien_demo, container docker compose cổng 2171) và cổng
# riêng (2173): không đụng tới database trong .env.
DEMO_ADDR ?= :2173
DEMO_DB_DSN ?= root:root@tcp(127.0.0.1:2171)/tinh_tien_demo?charset=utf8mb4&parseTime=True&loc=UTC
DEMO_ENV = APP_ENV=development DB_DSN='$(DEMO_DB_DSN)' HTTP_ADDR='$(DEMO_ADDR)' \
	PUBLIC_BASE_URL='http://localhost$(DEMO_ADDR)' UPLOAD_DIR=tmp/demo-uploads \
	JWT_SECRET=demo-only-secret FCM_CREDENTIALS_FILE= FCM_CREDENTIALS_BASE64=

# Xoá sạch rồi nạp lại dữ liệu mẫu (chạy lại bao nhiêu lần cũng được).
seed-demo: docker-up
	$(DEMO_ENV) go run ./cmd/seed -demo

# API demo: http://localhost:2173/docs
run-demo: docker-up
	$(DEMO_ENV) go run ./cmd/api

openapi-validate:
	docker run --rm -v "$(PWD)/api:/api" stoplight/spectral lint -F hint /api/openapi.yaml || \
	docker run --rm -v "$(PWD)/api:/api" openapitools/openapi-generator-cli validate -i /api/openapi.yaml

# Tải lại Scalar (trang /docs) nhúng trong API. Cần mạng; xong thì chạy lại API.
SCALAR_VERSION ?= 1.89.0
SCALAR_CDN = https://cdn.jsdelivr.net/npm/@scalar/api-reference@$(SCALAR_VERSION)
SCALAR_DIR = internal/app/scalar
scalar-update:
	mkdir -p $(SCALAR_DIR)
	curl -fsSL $(SCALAR_CDN)/dist/browser/standalone.js -o $(SCALAR_DIR)/standalone.js
	gzip -9nf $(SCALAR_DIR)/standalone.js
	curl -fsSL $(SCALAR_CDN)/LICENSE -o $(SCALAR_DIR)/LICENSE

openapi-ui:
	@echo "Scalar: http://localhost:2172"
	docker run --rm -p 2172:8080 \
		-v "$(PWD)/api:/docs:ro" \
		scalarapi/api-reference:0.6.41

mobile-test:
	@echo "=== Integration test: Flutter mobile endpoints ==="
	@TOKEN=$$(curl -s -X POST http://localhost:2170/api/v1/auth/login \
		-H "Content-Type: application/json" \
		-d '{"email":"owner","password":"owner123","device_name":"mobile"}' \
		| grep -o '"token":"[^"]*"' | cut -d'"' -f4); \
	echo "Token: $$TOKEN"; \
	echo "--- GET /api/v1/units ---"; \
	curl -s http://localhost:2170/api/v1/units -H "Authorization: Bearer $$TOKEN" | head -c 300; echo; \
	echo "--- GET /api/v1/categories ---"; \
	curl -s http://localhost:2170/api/v1/categories -H "Authorization: Bearer $$TOKEN" | head -c 300; echo; \
	echo "--- GET /api/v1/products ---"; \
	curl -s "http://localhost:2170/api/v1/products?per_page=5" -H "Authorization: Bearer $$TOKEN" | head -c 400; echo

openapi-gen-ts:
	mkdir -p clients/typescript
	docker run --rm -v "$(PWD):/local" openapitools/openapi-generator-cli generate \
		-i /local/api/openapi.yaml \
		-g typescript-axios \
		-o /local/clients/typescript \
		--additional-properties=supportsES6=true,npmName=tinh-tien-api-client
	@echo "Generated: clients/typescript/"

# ---- Deploy lên VPS (xem deploy/README.md) ----
deploy:
	@./scripts/deploy.sh

deploy-setup:
	@./scripts/deploy.sh setup

deploy-rollback:
	@./scripts/deploy.sh rollback

deploy-status:
	@./scripts/deploy.sh status

deploy-logs:
	@./scripts/deploy.sh logs
