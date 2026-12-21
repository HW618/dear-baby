SHELL := /usr/bin/env bash
.DEFAULT_GOAL := help

ifneq (,$(wildcard .env))
include .env
export
endif

POSTGRES_USER ?= dearbaby
POSTGRES_DB ?= dear_baby
PG_CONTAINER ?= dearbaby-postgres
OPENAPI_SPEC ?= api/openapi.yaml

.PHONY: help infra-up infra-down infra-ps infra-logs docker-up docker-down \
        docker-nas-up docker-nas-down \
        migrate-up migrate-down test-migrations \
        validate-openapi server-build server-run server-test server-vet server-fmt server-fmt-check \
        design-sync design-check check-all

help: ## 显示可用命令
	@grep -E '^[a-zA-Z0-9_-]+:.*?## .*$$' $(MAKEFILE_LIST) | awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-18s\033[0m %s\n", $$1, $$2}'

infra-up: ## 启动本地 PostgreSQL 16.2 + Redis 7.2 + MinIO
	docker compose up -d postgres redis minio minio-init

docker-up: ## 通过 docker-compose 构建并启动完整服务端与依赖栈
	docker compose up -d --build

docker-down: ## 停止全部 docker-compose 容器
	docker compose down

docker-nas-up: ## NAS/零依赖免配置：仅 server（首次进 /setup，数据在 ./nas-data）
	@mkdir -p ./nas-data
	docker compose -f docker-compose.nas.yml up -d --build

docker-nas-down: ## 停止 NAS 精简栈（保留 ./nas-data）
	docker compose -f docker-compose.nas.yml down

infra-down: ## 停止本地依赖容器（保留数据卷）
	docker compose down

infra-ps: ## 查看本地依赖容器状态
	docker compose ps

infra-logs: ## 查看依赖容器日志
	docker compose logs -f --tail=100

migrate-up: ## 按顺序执行全部 .up.sql 迁移到本地 PostgreSQL
	@for f in $$(ls -1 server/migrations/*.up.sql | sort); do \
		echo "Applying $$f ..."; \
		docker exec -i $(PG_CONTAINER) psql -U $(POSTGRES_USER) -d $(POSTGRES_DB) -v ON_ERROR_STOP=1 -f "/migrations/$$(basename $$f)"; \
	done

migrate-down: ## 按逆序执行全部 .down.sql 回滚本地 PostgreSQL
	@for f in $$(ls -1r server/migrations/*.down.sql); do \
		echo "Reverting $$f ..."; \
		docker exec -i $(PG_CONTAINER) psql -U $(POSTGRES_USER) -d $(POSTGRES_DB) -v ON_ERROR_STOP=1 -f "/migrations/$$(basename $$f)"; \
	done

test-migrations: ## 在隔离临时 PG 容器中运行迁移与 28 组约束探针测试
	./server/tests/run_migration_tests.sh

validate-openapi: ## 校验 api/openapi.yaml 契约完整性
	python3 scripts/validate_openapi.py $(OPENAPI_SPEC)

design-sync: ## 从 OpenDesign 源工程覆盖同步 V1.4 移动端与管理后台 V1.3 原型到仓库
	./scripts/sync_design_prototype.sh

design-check: ## 校验设计契约、原型结构与仓库副本同步状态
	python3 scripts/check_design_sync.py

server-fmt: ## 格式化 Go 代码
	cd server && gofmt -w .

server-fmt-check: ## 检查 Go 代码格式（gofmt）
	@unformatted=$$(cd server && gofmt -l .); \
	if [ -n "$$unformatted" ]; then \
		echo "以下 Go 文件未通过 gofmt 检查，请运行 make server-fmt："; \
		echo "$$unformatted"; \
		exit 1; \
	fi

server-vet: ## Go 静态检查
	cd server && go vet ./...

server-test: ## 运行 Go 服务端单元测试
	cd server && go test -v ./...

server-build: ## 编译 Go 服务端二进制到 bin/dearbaby-server
	mkdir -p bin
	cd server && go build -o ../bin/dearbaby-server ./cmd/server

server-run: ## 启动 Go 服务端 (加载当前环境 / .env)
	cd server && go run ./cmd/server

admin-reset-super: ## 应急重置超级管理员（EMAIL=...）
	cd server && go run ./cmd/adminctl reset-super --email "$(EMAIL)"

check-all: validate-openapi design-check server-fmt-check server-vet server-test ## 提交前综合检查 (OpenAPI + 设计同步 + Go fmt/vet/test)
