.DEFAULT_GOAL := help

DEMO_PROJECT ?= wrapeo-demo
COMPOSE = docker compose --env-file .env.demo -p "$(DEMO_PROJECT)"

.PHONY: help up analytics-up down cli core

help:
	@printf '%s\n' 'make up            Start Core and PostgreSQL' \
		'make analytics-up  Start Core, PostgreSQL, and Analytics' \
		'make down          Stop the local stack and keep its database' \
		'make cli           Build bin/wrapeo for this machine' \
		'make core          Build bin/wrapeo-core for this machine'

up: .env.demo
	$(COMPOSE) up --build --wait

analytics-up: .env.demo
	@sh scripts/start-demo-analytics.sh "$(DEMO_PROJECT)"

down:
	@if [ -f .env.demo ]; then $(COMPOSE) down --remove-orphans; fi

cli:
	mkdir -p bin
	go build -trimpath -o bin/wrapeo ./packages/cli

core:
	mkdir -p bin
	go build -trimpath -o bin/wrapeo-core ./packages/core

.env.demo:
	@set -eu; umask 077; \
		tmp=$$(mktemp .env.demo.XXXXXX); \
		trap 'rm -f "$$tmp"' 0; \
		token=$$(openssl rand -hex 32); \
		password=$$(openssl rand -hex 32); \
		printf 'WRAPEO_TOKEN=%s\nWRAPEO_POSTGRES_PASSWORD=%s\n' "$$token" "$$password" > "$$tmp"; \
		ln "$$tmp" "$@" 2>/dev/null || test -s "$@"
