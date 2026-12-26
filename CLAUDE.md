# Smart Campaign Composer

A marketer writes a campaign brief in natural language. Claude proposes an audience segment plus SMS and email content, a human approves, and the system sends through a queue to a mock provider while a dashboard shows live status.

This is a case study with a 7-day deadline. The full brief is below; read it before planning any feature.

@docs/TASK.md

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

These come from the brief. Do not weaken them to make something else easier, and cover each with tests.

- **LLM output is untrusted input.** It must be structured JSON and pass backend validation before use. Never execute it as SQL; build queries from the validated segment rule with allowlisted fields and operators and bound parameters.
- **Nothing is sent without human approval.** What is sent is exactly what was approved, including any edits.
- **Channel consent is enforced in the backend.** No SMS without SMS permission, no email without email permission.
- **Content limits are enforced in the backend**, including after a human edit: SMS at most 160 characters, email subject at most 80.
- **At most 100 messages per second per channel**, in total across all workers.
- **The same message never reaches the same person twice**, including across retries, worker restarts, and repeated approval requests.
- **No real messages.** Sending only ever targets the mock provider.
- **Tests never need a real API key or call the real Claude API.** Keep the LLM behind an interface with a mock implementation.

## Technology

- Fixed by the brief: Vue.js frontend, Go or PHP backend, Claude API.
- **Not decided yet:** Go vs PHP, database, queue, live update transport, libraries. Propose options with trade-offs and let the user choose. Once decided, record it in `DECISIONS.md` and update this section.
- Check the current Claude API documentation before writing or changing LLM integration code. Do not rely on memory for model names, parameters, or features.

## Entry points to keep working

- `docker compose up` starts everything from a clean clone, including seed data and the mock provider.
- `make test` runs all tests.

## Documentation

- `DECISIONS.md`: add an entry when an important decision is made, with the context, the choice, the alternatives, and the reason. Do not reconstruct it at the end.
- `README.md`: setup and a short architecture summary. List anything unfinished honestly.
- `docs/TASK.md`: the brief as given. Do not edit it to match the implementation.

## Secrets and session exports

- The app reads `ANTHROPIC_API_KEY` from `.env`. Never commit `.env`; keep `.env.example` current with placeholder values.
- Every Claude working session must be exported to `ai-sessions/`. Before committing an export, remove API keys, tokens, and personal information (emails, phone numbers, local home paths). Do not otherwise edit what was said.

## Working style

- The user has to explain and defend every part of this code in a review meeting. Prefer simple, readable solutions, and explain non-obvious choices when making them.
- Get the core flow solid first: brief, segment, content, approval, sending, tracking. Start bonus items only when it works end to end and the user agrees.
- Report what was actually verified and how. Say so when something was not tested.
