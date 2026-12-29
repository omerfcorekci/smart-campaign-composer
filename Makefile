TEST_COMPOSE = docker compose -f docker-compose.test.yml

.PHONY: test test-backend test-frontend

# Everything runs in containers; only Docker is needed.
test: test-backend test-frontend

test-backend:
	$(TEST_COMPOSE) up --build --no-attach postgres --exit-code-from backend-test backend-test; \
	status=$$?; $(TEST_COMPOSE) down; exit $$status

test-frontend:
	$(TEST_COMPOSE) up --build --exit-code-from frontend-test frontend-test; \
	status=$$?; $(TEST_COMPOSE) down; exit $$status
