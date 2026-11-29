.DEFAULT_GOAL := help

DEMO_PROJECT ?= wrapeo-demo
COMPOSE = docker compose --env-file .env.demo -p "$(DEMO_PROJECT)"

.PHONY: help up down cli

help:
	@printf '%s\n' 'make up    Start the local Core and PostgreSQL demo' \
		'make down  Stop the demo and keep its database' \
		'make cli   Build bin/wrapeo for this machine'

up: .env.demo
	$(COMPOSE) up --build --wait

down:
	@if [ -f .env.demo ]; then $(COMPOSE) down; fi

cli:
	mkdir -p bin
	go build -trimpath -o bin/wrapeo ./cmd/wrapeo

.env.demo:
	@set -eu; umask 077; \
		tmp=$$(mktemp .env.demo.XXXXXX); \
		trap 'rm -f "$$tmp"' 0; \
		token=$$(openssl rand -hex 32); \
		password=$$(openssl rand -hex 32); \
		printf 'WRAPEO_TOKEN=%s\nWRAPEO_POSTGRES_PASSWORD=%s\n' "$$token" "$$password" > "$$tmp"; \
		ln "$$tmp" "$@" 2>/dev/null || test -s "$@"
