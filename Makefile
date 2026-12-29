TEST_COMPOSE = docker compose -f docker-compose.test.yml
E2E_COMPOSE = docker compose -f docker-compose.yml -f docker-compose.e2e.yml

.PHONY: test test-backend test-frontend test-e2e

# Everything runs in containers; only Docker is needed.
test: test-backend test-frontend test-e2e

test-backend:
	$(TEST_COMPOSE) up --build --no-attach postgres --exit-code-from backend-test backend-test; \
	status=$$?; $(TEST_COMPOSE) down; exit $$status

test-frontend:
	$(TEST_COMPOSE) up --build --exit-code-from frontend-test frontend-test; \
	status=$$?; $(TEST_COMPOSE) down; exit $$status

# Starts the whole app with an empty database and removes it afterwards.
test-e2e:
	$(E2E_COMPOSE) run --rm --build e2e; \
	status=$$?; $(E2E_COMPOSE) down -v; exit $$status
