.DEFAULT_GOAL := help

# Keep the PostgreSQL volume and credentials of existing local installations.
LOCAL_ENV = $(or $(wildcard .env.local),$(wildcard .env.demo),.env.local)
COMPOSE_PROJECT_NAME ?= $(if $(filter .env.demo,$(LOCAL_ENV)),wrapeo-demo,wrapeo-local)
LOCAL_STATE = $(if $(filter .env.demo,$(LOCAL_ENV)),.wrapeo-demo,.wrapeo-local)/$(COMPOSE_PROJECT_NAME)
LOCAL_AUTH_FILES = $(wildcard $(LOCAL_STATE)/candidate.env $(LOCAL_STATE)/agent-admin.env)
COMPOSE = env -u WRAPEO_TOKEN -u WRAPEO_POSTGRES_PASSWORD -u WRAPEO_CANDIDATE_TOKEN \
	-u WRAPEO_AGENT_ADMIN_TOKEN docker compose --env-file "$(LOCAL_ENV)" \
	$(foreach file,$(LOCAL_AUTH_FILES),--env-file "$(file)") -p "$(COMPOSE_PROJECT_NAME)" -f compose.yaml

LOCAL_RUNNER_ENV = WRAPEO_RUNNER_TOKEN_PATH="$(abspath $(LOCAL_STATE))/runner-token" \
 WRAPEO_SECRET_KEY_PATH="$(abspath $(LOCAL_STATE))/procedure-key" WRAPEO_RUNNER_IMAGE=wrapeo-runner:$(COMPOSE_PROJECT_NAME)

.PHONY: help up analytics-up down cli core

help:
	@printf '%s\n' 'make up            Start Core, PostgreSQL, and Runner' \
		'make analytics-up  Start Core, PostgreSQL, Runner, and Analytics' \
		'make down          Stop the local stack and keep its database' \
		'make cli           Build bin/wrapeo for this machine' \
		'make core          Build bin/wrapeo-core for this machine'

up: $(LOCAL_ENV)
	sh deploy/company/init-runner.sh "$(LOCAL_STATE)"
	$(LOCAL_RUNNER_ENV) $(COMPOSE) up --build --wait

analytics-up: $(LOCAL_ENV)
	@sh scripts/start-local-analytics.sh "$(COMPOSE_PROJECT_NAME)" "$(LOCAL_ENV)" "$(LOCAL_STATE)"

down:
	@if [ -f "$(LOCAL_ENV)" ]; then $(LOCAL_RUNNER_ENV) $(COMPOSE) down --remove-orphans; fi

cli:
	mkdir -p bin
	go build -trimpath -o bin/wrapeo ./packages/cli

core:
	mkdir -p bin
	go build -trimpath -o bin/wrapeo-core ./packages/core

$(LOCAL_ENV):
	@set -eu; umask 077; \
		tmp=$$(mktemp "$@.XXXXXX"); \
		trap 'rm -f "$$tmp"' 0; \
		token=$$(openssl rand -hex 32); \
		password=$$(openssl rand -hex 32); \
		printf 'WRAPEO_TOKEN=%s\nWRAPEO_POSTGRES_PASSWORD=%s\n' "$$token" "$$password" > "$$tmp"; \
		ln "$$tmp" "$@" 2>/dev/null || test -s "$@"
