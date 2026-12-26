# Task: Smart Campaign Composer

> English translation of the Insider One AI Developer Case Study (2026), merged from two Turkish sources:
>
> - **Case page:** https://claude.ai/artifact/Vdtq1yNTx4buTo9A1jTvmj
> - **Case email:** the message that came with the case, with more detailed delivery and evaluation criteria
>
> This file records the brief as given. Our own choices belong in `DECISIONS.md`, not here.

Build an end-to-end system that uses Claude to turn a campaign request, written by a marketer in natural language, into a target audience plus SMS and email messages, submits them for approval, sends them, and shows their status live.

| | |
|---|---|
| Frontend | Vue.js on the case page; our choice according to the email |
| Backend | Go or PHP |
| LLM | Claude API |
| Deadline | Within 7 days |

### Where the sources differ

The email is the more detailed source, so we follow it where the two differ.

| Topic | Case page | Case email |
|---|---|---|
| Frontend | Vue.js | Framework is our choice |
| Claude Code session records | `/export` output | Raw `.jsonl` files; `/export` alone is not enough |
| `.env` | Key is read from `.env`, with a `.env.example` | Same key, but the app must also start with no `.env` file at all |

## Business context

Insider One customers send SMS and email to millions of people every day. Preparing a campaign means defining the audience, writing copy for each channel, and respecting character limits. In this case study, the marketer only writes what they want, Claude proposes the rest, and a human makes the final decision.

## User flow

Example brief (original Turkish input):

> "Son 30 günde sepetine ürün ekleyip alışveriş yapmayan İstanbul'daki kullanıcılara %30 indirim hatırlatması gönder. Samimi ama kısa olsun."

In English: "Send a 30% discount reminder to users in Istanbul who added a product to their cart in the last 30 days but did not make a purchase. Keep it friendly but short."

1. **Audience is extracted.** Claude produces a segment rule from the brief; the UI shows how many people it will reach.
2. **Messages are generated.** SMS and email content is streamed to the screen.
3. **A human approves.** The marketer previews, edits if needed, and approves.
4. **Messages are sent.** They go through a queue to the mock provider.
5. **Progress is tracked live.** A dashboard shows the delivery status.

No real person receives a message. Recipients are fake users we create, and sending goes to a mock provider we write.

The core user flow must work completely and coherently from end to end. The happy path alone is not enough: the system must behave in a controlled, predictable way in unexpected situations.

## Functional requirements

### Audience and consent

- The segment rule produced by Claude is validated in the backend; LLM output is never executed directly as SQL.
- A user who has not given permission for a channel is not messaged on that channel.
- The design must cover a user who withdraws permission **after** the campaign is approved.

### Content

- Content must fit channel limits: SMS at most 160 characters, email subject at most 80 characters.
- Personalization variables such as `{{first_name}}` are supported.

### Sending

- Asynchronous queue, at most 100 messages per second per channel. The limit must hold when several workers run.
- The same message is never sent to the same person twice, including when the same approval arrives twice or several workers run.
- The retry strategy is ours to design, and it must obey the provider's `Retry-After` header.
- The design must cover the case where the provider accepts a message but the connection drops before it can respond.

### Tracking

- Live delivery status, plus metrics and health check endpoints.

## AI requirements

The most important part of the case. Calling Claude is not enough; its output has to be made reliable.

- **Validation:** Claude's output must be structured (JSON) and checked in the backend.
- **Untrusted input:** the brief is treated as untrusted user input (prompt injection), and we explain how this is handled.
- **Measured correctness:** show how the correctness of the generated rule and content is measured, for example with a small eval set of sample briefs and expected results.
- **Testability:** tests must run with a mock LLM, without a real API key.

Trying the real Claude API is entirely optional. If we do, the README must say so and include evidence (outputs, logs, or the relevant part of a session record). Claims without evidence cannot be verified by the reviewers.

## Resources

**Claude API key:** the application reads its key from the `ANTHROPIC_API_KEY` variable in the `.env` file, and the repo includes a `.env.example`. Without a key, the application works end to end with a mock LLM. Trying the real model requires our own API key from the Claude Console.

We also have to prepare:

- **Fake user data:** a seed of a few thousand users. The fields are up to us (for example name, email, phone, city, purchase history, channel permissions).
- **Mock SMS/email provider:** a simple service that imitates a real one. It must occasionally return errors, delays, and 429s, so that retry and rate limit logic can really be tested. 429 responses carry a `Retry-After` header, which may be in seconds or in HTTP date format.

The database, queue, and libraries are our choice.

## Deliverables

- [ ] GitHub or GitLab repository, **public** until the evaluation is finished
- [ ] One-command setup with `docker compose up`, including seed data and the mock provider. It must start **without a `.env` file** and work end to end with the mock LLM when there is no API key
- [ ] Tests that run with `make test` and pass **with nothing installed except Docker** (no Go, Node, PHP, Python, Playwright, and so on) and without an API key
- [ ] `README.md`: setup steps, a short architecture summary, and anything left unfinished
- [ ] `DECISIONS.md`: important technical decisions, the alternatives considered, and the reasons
- [ ] A project-specific `CLAUDE.md` or `AGENTS.md` (see [evaluation area 5](#5-project-structure-and-documentation-for-ai-assisted-development))
- [ ] `ai-sessions/`: raw records of the AI working sessions (see [AI session records](#ai-session-records))

The repository link is sent by replying to the case email with Reply All.

## Bonus (optional)

- Scheduled sending
- A/B variants
- Content in the user's language
- CI pipeline

All of these are fully optional and cost no points if left out. Extra features earn nothing while core requirements are missing.

## Evaluation

| Area (case page) | Weight |
|---|---|
| LLM integration | 25% |
| Architecture and decisions | 20% |
| Backend reliability | 20% |
| Frontend | 20% |
| Tests and code quality | 15% |

The email describes what the reviewers look at:

### 1. Use of AI and approach to problem solving

AI tools such as Claude Code and Cursor are allowed and encouraged. What matters is how the problem is framed for the AI, how the AI is directed, whether its suggestions are questioned and alternatives weighed, whether the generated code is understood and verified, and whether the developer finds errors and makes their own technical decisions.

- The session records should show moments such as rejecting an AI suggestion, finding a bug while reviewing a diff, or changing direction by the developer's own decision.
- If code was reviewed outside the session, for example in an IDE, it is enough to report the findings in the session in the developer's own words.
- Having only the AI run tests and reviews does not replace verification by the developer.

### 2. Technical architecture and decisions

- Architecture that fits the needs of the problem, with clearly separated responsibilities
- Security, scalability, and maintainability
- The right technical solutions without unnecessary complexity
- Alternatives and trade-offs, with `DECISIONS.md` explaining why and not only what

A larger architecture or features outside the scope do not mean a better evaluation by themselves.

### 3. Functional requirements and reliability

The points listed under [Functional requirements](#functional-requirements) and [AI requirements](#ai-requirements), especially beyond the happy path.

### 4. Tests, verification, and a working product

- Core flows and critical scenarios are tested, including the reliability points above, with positive and negative cases.
- `make test` works and passes in a clean environment.
- The application can be set up by following the README, with no extra intervention.
- Frontend and backend work together as a whole.
- We show how we verified that the solution works instead of assuming it.

### 5. Project structure and documentation for AI-assisted development

Another developer or an AI coding agent should be able to understand and extend the project easily.

- Clear, modular project structure
- README and technical documentation that are current and correct
- A committed `CLAUDE.md` or `AGENTS.md`, not ignored by git, with the commands, architecture, and project-specific rules
- Rules, skills, and hooks, if used, that really support the project and are current at delivery
- Documented commands and processes that work

Wrong or outdated information, such as a broken command, a wrong file name, or a rule that no longer applies, counts against the evaluation. Little but correct documentation is preferred over extensive but outdated documentation.

### 6. Scope and prioritization

- Focus on the core flow first and complete features end to end.
- State unfinished and deliberately excluded items, known limitations, and possible improvements openly in the README.
- Admitting a gap does not cost points by itself; hiding a known gap does. The limitations section must stay in the README and be current at delivery.

## AI session records

Raw records of **all** AI working sessions go into `ai-sessions/`.

- **Claude Code:** the raw `.jsonl` file of every session, one file per session, from `~/.claude/projects/<project-folder>/`. `/export` output does not contain tool outputs, so it can only be added alongside the raw files.
- **Claude.ai:** share links of the conversations.
- **Other AI tools** (ChatGPT, Gemini, Cursor, Codex, and so on): state which tool was used and for what, and add a share link or export. Also state it if prompts were prepared with another AI tool. This is not a problem in itself; hiding it is.

Rules for the records:

- They must be original, not summarized, rewritten, or edited afterwards.
- API keys, passwords, and personal information are masked before submission. Nothing else is deleted or summarized.
- If a session cannot be shared, `ai-sessions/README.md` explains why.
- Files are committed to the repository, not uploaded to external storage. If file size is a problem, contact the Insider One team.

The records are not used to measure how much AI was used.

## Submission checklist

- [ ] The repository is public, and `docker compose up` works in a clean clone without a `.env` file.
- [ ] `make test` works and passes without extra development dependencies or an API key.
- [ ] The setup steps, architecture summary, and known limitations in the README are current.
- [ ] `DECISIONS.md` and `CLAUDE.md` or `AGENTS.md` are in the repository and match the code.
- [ ] `ai-sessions/` contains the raw records of all AI sessions, including the latest changes.
- [ ] The commit history consists of small, meaningful steps and has not been rewritten.
- [ ] API keys, passwords, and personal information are masked.

## Next step

If the project is reviewed positively, there is a 30-minute review meeting to discuss the solution and the decisions behind it. Questions and requests for extra time can be sent to the Insider One team.
