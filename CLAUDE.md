# Smart Campaign Composer

A marketer writes a campaign brief in natural language. Claude proposes an audience segment plus SMS and email content, a human approves, and the system sends through a queue to a mock provider while a dashboard shows live status.

@docs/REQUIREMENTS.md

## Language

The user may write in Turkish. Reply in the language they use, but **everything that goes into the repo is in English**: Markdown files, identifiers, comments, log and error messages, test names, UI text, commit messages, and branch names.

Two exceptions:

- Product data that is naturally Turkish: sample briefs, seed names and cities, generated campaign content, and test fixtures for these.
- Session exports in `ai-sessions/`, which keep the original conversation language.

## Git history

A clean, readable history is a requirement of this project. Commit as the work progresses, not in one dump at the end.

- One logical change per commit. If the message needs "and", split it.
- Keep unrelated changes apart: no refactors, formatting, or dependency bumps mixed into a feature commit.
- Put a feature's tests in the same commit as the feature.
- Order commits so each one builds on the last and leaves the project working. Run the relevant tests before committing.
- Use Conventional Commits: `type(scope): summary`, with an imperative, lowercase summary of at most 72 characters. Types: `feat`, `fix`, `refactor`, `test`, `docs`, `chore`, `build`, `ci`, `perf`.
- Add a body when the reason for the change is not obvious from the diff.
- Commit to `main` and push after each finished piece of work. Do not rewrite history that has been pushed.
- Review `git diff --staged` before every commit. Stage files by name, not with `git add -A`.

## Rules that must always hold

Do not weaken these rules to make something else easier, and cover each with tests.

- **The brief is untrusted input.** Treat it as possible prompt injection: pass it to Claude as data, never as instructions, and make sure no brief can bypass validation, consent, limits, or approval.
- **LLM output is untrusted input.** It must be structured JSON and pass backend validation before use. Never execute it as SQL; build queries from the validated segment rule with allowlisted fields and operators and bound parameters.
- **Nothing is sent without human approval.** What is sent is exactly what was approved, including any edits.
- **Channel consent is enforced in the backend.** No SMS without SMS permission, no email without email permission. This includes a user who withdraws permission after the campaign was approved.
- **Content limits are enforced in the backend**, including after a human edit: SMS at most 160 characters, email subject at most 80.
- **At most 100 messages per second per channel**, in total across all running workers. Retries count toward the limit.
- **The same message never reaches the same person twice**, including across retries, several workers, worker restarts, repeated approval requests, and a provider that accepted a message but dropped the connection before responding.
- **`Retry-After` is obeyed** on 429 responses, in both seconds and HTTP date format.
- **No real messages.** Sending only ever targets the mock provider.
- **Tests never need a real API key or call the real Claude API.** Keep the LLM behind an interface with a mock implementation.
- **LLM quality is measured, not assumed.** Keep a small eval set of sample briefs with expected results, and update it when prompts or schemas change.

## Technology

- **Backend:** Go with `net/http`, `pgx` (handwritten SQL, no ORM or code generation), and `goose` for migrations.
- **LLM:** Claude API through the official Anthropic Go SDK. By default the SDK already retries connection errors, 408, 409, 429, and 5xx up to two times and obeys `retry-after`, so take that into account before adding any retry around it.
- **Database and send queue:** PostgreSQL for both, with River as the queue library and no separate queue service. A River job carries only the message ID; content, delivery status, and history live in the `messages` table. The rate limit and duplicate protection are our own code, not River's (see decision 7 in `DECISIONS.md`).
- **Live updates:** Server-Sent Events.
- **Frontend:** React, TypeScript, Vite, Tailwind, shadcn/ui, and TanStack Query. No global state management library for now.
- **Tests:** a real PostgreSQL instead of a mock database, Go's race detector for concurrency tests, and Playwright end-to-end tests for the main user flow. All of them run in Docker.
- For new choices, propose options with trade-offs and let the user choose. Once decided, record important ones in `DECISIONS.md` and update this section.
- Check the current Claude API documentation before writing or changing LLM integration code. Do not rely on memory for model names, parameters, or features.

## Commands

- `docker compose up` starts everything, with migrations and seed data, on http://localhost:3000. It must keep working from a clean clone and **without a `.env` file**; with no API key, the app must run end to end on the mock LLM.
- `docker compose up -d --scale worker=4` changes the number of workers. http://localhost:8081/stats shows what the mock provider received.
- `make eval` measures the language model with the briefs in `backend/internal/eval/cases.json`. With a key in `.env` it calls the Claude API and costs money, so ask the user first. `make eval-local` uses the user's Claude Code login instead and counts toward their plan; ask first as well.
- `make test` runs all tests; `make test-backend`, `make test-frontend`, and `make test-e2e` run one part. They must pass on a machine that has **only Docker installed** (plus `make`), with no API key. Run test tooling in containers; never require a local Go, Node, or browser.

## Layout

- `backend/cmd/`: one `main` package per process: `api`, `worker`, `provider` (mock), and `migrate` (migrations and seed, then exits). `eval` measures the language model and is not part of the running app.
- `backend/internal/api`: HTTP handlers. Errors shown to the user never contain internal details; those go to the log.
- `backend/internal/audience`: brief to validated rule to number of people.
- `backend/internal/segment`: the only way from a rule to SQL. A new condition needs its type, validation, SQL, and tests for accepted and rejected input here, and its text in `frontend/src/describeCondition.ts`.
- `backend/internal/content`: checks for campaign text. Text from the model and from an edit goes through the same `Validate`.
- `backend/internal/campaign`: stores campaigns, lets the model write the text, allows one correction, and approves. An approval is one transaction; do not query through the pool inside it.
- `backend/internal/delivery`: the send worker, the shared rate limit, and the provider client. Every request to the provider needs its own slot from `Limiter`, and every attempt for a message uses the same idempotency key. Set the status `sending` before a request, and end a message that was `sending` only with the provider's answer or after `Void`; otherwise a cancellation is no longer certain.
- `backend/internal/tracking`: delivery counts and metrics, read from the `messages` table only.
- `backend/internal/mockprovider`: the provider's failures and counters.
- `backend/internal/llm`: the `Client` interface, the Claude client, and the mock. Its output is untrusted. The instructions are in `prompts/`, and the app and the eval build their prompts with the same code. After a change to prompts or schemas, update the eval cases if needed and measure again.
- `backend/internal/eval`: the eval set and its scoring.
- `backend/internal/database/migrations/`: SQL migrations.
- `backend/internal/database/dbtest`: gives a test its own migrated PostgreSQL database. Use it instead of mocking the database.
- `frontend/src/`: React app. `components/ui/` holds generated shadcn/ui components; add only the ones in use. nginx serves it and forwards `/api/x` to `/x` on the API.
- `e2e/`: Playwright tests. They run against `docker-compose.yml` with the changes in `docker-compose.e2e.yml`, in a separate project with an empty database.

## Documentation

Little and correct beats extensive and stale. When a change affects a documented command, file name, rule, or design, update the document in the same commit. Never document something as working before it does.

- `CLAUDE.md`: this file. Keep commands, architecture, and rules in line with the code, and delete rules that no longer apply.
- `DECISIONS.md`: add an entry when an important decision is made, with the context, the choice, the alternatives, and the reason. Do not reconstruct it at the end. The reasons come from the user, often as rough notes in Turkish: translate them and polish the wording, but keep the meaning and do not add reasons they did not give. If a reason is missing, ask for it.
- `README.md`: setup steps, a short architecture summary, and a limitations section. List unfinished and deliberately excluded items openly, and never remove that section. If the real Claude API was tried, say so and link the evidence.
- `docs/REQUIREMENTS.md`: product requirements.

## Secrets and session records

- The app reads `ANTHROPIC_API_KEY` from the environment or `.env`. Never commit `.env`; keep `.env.example` current with placeholder values.
- The **raw `.jsonl` file** of every Claude Code session goes into `ai-sessions/`, one file per session, including subagent transcripts. They are in `~/.claude/projects/-Users-<user>-Desktop-smart-campaign-composer/`. `/export` output is not enough on its own.
- Before committing a record, mask API keys, passwords, tokens, and personal information (names, emails, phone numbers, local home paths). Change nothing else: no summarizing, rewriting, or removing parts of the conversation.
- If a session cannot be included, or another AI tool was used, state it in `ai-sessions/README.md`.
- The repository becomes public for submission. Treat everything committed as public from the start.
## Working style

- Prefer simple, readable solutions, and explain non-obvious choices when making them.
- After each feature, point the user to the parts worth reviewing (critical files, trade-offs, likely failure points) and leave room for their findings. Tests and reviews run by Claude do not replace the user's own verification. Never write a review, finding, or decision on the user's behalf.
- Present real alternatives for important choices, and follow the user's decision when they reject a suggestion.
- Get the core flow solid first: brief, segment, content, approval, sending, tracking. Start optional features only when it works end to end and the user agrees.
- Report what was actually verified and how. Say so when something was not tested.
