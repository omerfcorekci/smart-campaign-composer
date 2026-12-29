TEST_COMPOSE = docker compose -f docker-compose.test.yml
E2E_COMPOSE = docker compose -f docker-compose.yml -f docker-compose.e2e.yml

.PHONY: test test-backend test-frontend test-e2e eval eval-local eval-image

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

EVAL = $(TEST_COMPOSE) run --rm -T eval

# Measures the language model. With a key in .env this calls the Claude API and
# costs money; without one it measures the mock.
eval: eval-image
	$(EVAL) run > evals/out/report.json

# The same with the Claude Code CLI on this machine instead of an API key. This
# needs Node and a signed-in `claude`, and counts toward your plan's limits.
eval-local: eval-image
	$(EVAL) export > evals/out/requests.json
	node evals/claude-code.mjs evals/out/requests.json > evals/out/answers.json
	$(EVAL) score < evals/out/answers.json > evals/out/report.json

eval-image:
	mkdir -p evals/out
	$(TEST_COMPOSE) build eval
