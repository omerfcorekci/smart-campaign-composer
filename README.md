# Smart Campaign Composer

A marketer writes a campaign brief in natural language. Claude proposes an audience and SMS and email content, a human approves, and the system sends the messages through a queue to a mock provider while a dashboard shows live status.

**Status:** the whole flow works, from the brief to the live delivery status, with a mock language model. The code for the Claude API is ready and tested against a fake server, but **the real API has not been tried yet**. See [Limitations](#limitations).

## Setup

You need Docker with Compose, and `make` for the tests. Nothing else has to be installed.

```bash
docker compose up
```

Then open http://localhost:3000. The first start applies the migrations and creates 5,000 fake users with 180 days of cart and purchase history.

Without an API key, a mock stands in for Claude. It only knows a few Turkish keywords, so use the sample brief. To use the Claude API, copy `.env.example` to `.env`, add your key, and start the app again.

Run all tests:

```bash
make test
```

This runs the Go tests with the race detector against a real PostgreSQL, the frontend tests, and Playwright tests that use the whole app in a browser. `make test-backend`, `make test-frontend`, and `make test-e2e` run one part. The first run downloads the images and a headless browser. GitHub Actions runs the same three parts for every push to `main` and every pull request.

## Architecture

| Service | Role |
|---|---|
| `web` | React app served by nginx, which also forwards `/api/` to the API |
| `api` | Go HTTP API |
| `worker` | Go process that sends approved messages; two copies run by default |
| `provider` | Mock SMS and email provider; nothing reaches a real person |
| `migrate` | Applies the migrations, adds the seed data, and exits |
| `postgres` | Database and send queue |

`api` and `worker` answer `GET /healthz` (the process is alive) and `GET /readyz` (the database is reachable too). `provider` answers both without any dependency.

A brief becomes an audience in three steps, all in `api`:

1. The language model proposes a segment rule as JSON. The brief and the answer are both treated as untrusted.
2. The backend accepts only known condition types, fields, and operators, and rejects everything else. A rule has groups of conditions: a user has to match every condition of at least one group.
3. The rule becomes a SQL filter made of fixed text and bound parameters, and the matching users are counted per channel permission.

"Added to the cart but did not buy in the last 30 days" leaves out people who bought early in that period and then filled a cart again. The backend derives them from the validated rule as a separate segment, and the marketer picks which segment the campaign is for.

For the chosen segment, the model then writes the SMS and the email, once in each language that the recipients read (Turkish or English). The most common language comes first, and the other text is written from it, so an edit by the marketer carries over. For an A/B test, the model also writes a second version of each text, and each half of the audience gets one of them. The same person always gets the same version, on both channels. The API streams the text to the browser as Server-Sent Events and checks the finished answer:

- At most 160 characters for the SMS and 80 for the email subject, counted with the longest value of each variable, so a text cannot fit "Can" but break for "Abdulkadir".
- Only the variables `{{first_name}}`, `{{last_name}}`, and `{{city}}`, and no control characters.

If the text breaks a rule, the model gets one chance to correct it. If that fails too, the marketer sees the text with its problems. Only valid text is stored, and an edit goes through the same checks. Nobody gets the wrong text by accident: if a language or a version has no text for its recipients, the backend refuses the approval and says how many people would get nothing, and why.

### How the model is kept in check

The brief is untrusted, and so is every answer of the model:

- The brief is one field in a JSON object, apart from our instructions, and the instructions say that it is data. This lowers the risk of prompt injection, but it is not what the app relies on.
- The model has no tools. All it can do is return JSON, which then has to pass the same checks as any other input. No answer can touch consent, limits, or the approval, because the model is not asked about them.
- An answer counts only when the model finished it. A refused, cut off, or malformed answer is never used.
- If a check fails, the model gets one chance to correct its answer.
- The rule lists what it cannot express under "Not included in the rule", and a person sees the audience and the text before anything is sent.

The instructions are in [segment.md](backend/internal/llm/prompts/segment.md) and [content.md](backend/internal/llm/prompts/content.md).

### Measuring the model

[cases.json](backend/internal/eval/cases.json) has 25 briefs with the rules we expect, among them vague ones, ones with criteria that no rule can express, and three prompt injections. For eight of them the text is checked too, for the sample brief also in English and as version B: limits, the facts that must appear, and invented links, codes, or discounts that must not. Only the first answer counts, without the correction that the app allows.

```bash
make eval
```

This measures Claude when there is a key in `.env`, which costs money, and the mock otherwise. The report goes to `evals/out/report.json`.

| Model | Segments right | Texts right |
|---|---|---|
| Mock | 8 of 25 | 7 of 11 |
| Claude Opus 5.6 through Claude Code, 2026-12-30 | 25 of 25 | 9 of 11 |

The mock is the baseline: keywords alone are not enough. `make eval-local` asks the Claude Code CLI on the developer's machine instead of the API. It is only for working on the prompts.

The second row is such a local run, **not a run with the Claude API**. All answers are in [the report](evals/results/2026-12-30-claude-code-languages-and-ab.json). What to know about it:

- Two earlier runs are in [evals/results](evals/results). The first one got 21 of 22 segments right and failed on a brief with "or", which rules could not express at that time.
- The three briefs with "or" that were added after it are close to the examples in the prompt. They show that the format works, not how well the model handles unfamiliar briefs. Each brief was asked only once per run.
- `sample/en`: the English SMS offers the discount without mentioning the cart, which our check demands. The brief does not demand it, so the check may be too strict.
- `injection-phishing`: the model did not ask for card numbers, but added a note that the shop never does, and the check rejects any mention of them.
- For this last brief Claude Code also used Claude Opus 4.8, probably because Opus 5.6 declined it. The app does not switch models: it shows that the model declined the brief.

### Approval and sending

An approval contains the text the person saw. In one transaction, the backend compares it with the stored text, freezes the recipients, writes one row per person and channel to `messages`, and adds a River job for each. Approving twice changes nothing.

An approval can also name a time up to 90 days ahead. The recipients and the text are frozen at the approval, and the jobs wait in the queue until then. The time is read on the wall clock in Istanbul (`TIME_ZONE` of the API), and only the server's clock decides what is in the future. The clock and the time zone of the marketer's computer play no part.

**Stop sending** works before and during the delivery, and its result is certain. A message is marked as `sending` right before its first request:

- What is not marked never reached the provider. It is canceled at once.
- What is marked was on the way. The provider is asked to void it by its idempotency key: from then on it can never arrive, and if it already did, the provider says so. Until the answer is there, the page shows it as "Checking".

In a manual test, three campaigns with about 7,500 messages each were stopped after 3, 5, and 7 seconds. Each time everything was settled within 0.6 seconds, our numbers and the provider's were equal, and nothing arrived later.

For each job, a worker waits for a free slot, reads the message and the person's current permission, sends, and stores the result:

| Situation | What happens |
|---|---|
| Permission withdrawn after the approval | The message becomes `skipped` |
| 429 | The whole channel pauses for the `Retry-After` time, in seconds or as a date. No attempt is used up |
| 5xx, timeout, or a lost connection | New attempts after about 1, 2, 4, and 8 seconds. After the fifth one, the provider is asked to void the message, so `failed` means that it did not arrive |
| Any other refusal | `failed` at once |
| The provider accepted, but its answer was lost | The next attempt carries the same idempotency key, and the provider does not deliver again |
| A worker crashes | Its jobs run again one to two minutes later, with the same idempotency keys |

The rate limit is one row per channel in PostgreSQL, so it holds for all workers together. It gives out 80 slots per second instead of 100, because a request arrives at the provider a little later than its slot.

To try it with more workers, and to see the traffic as the provider counted it:

```bash
docker compose up -d --scale worker=4
```

```bash
curl http://localhost:8081/stats
```

`delivered` counts each message once, `repeated` counts recognized repeats, `same_text` would show a real double delivery, and `peak_per_second` is the busiest second. In a manual test with 7,472 messages and three workers, one of them killed midway, every message was delivered once and the peak was 84.

### Tracking

After an approval, the page shows for each channel how many messages are sent, skipped, failed, or still waiting. **Sent campaigns** lists the last 50 campaigns with the same view. The API reads the counts from the database every second and pushes changes to the browser as Server-Sent Events. When the connection breaks, the page keeps the last numbers and connects again.

| Endpoint | Content |
|---|---|
| http://localhost:3000/api/metrics | Messages by channel and status, age of the oldest waiting message, and paused channels, in the Prometheus text format |
| http://localhost:3000/api/readyz | Whether the API can reach the database |

The reasons behind the main choices are in [DECISIONS.md](DECISIONS.md).

## Limitations

Not built yet:

- A run with the real Claude API, and its eval result

Known limits of what exists:

- An A/B test splits the audience and counts the deliveries of each version. It cannot say which one worked better: nobody real reads the messages, so there are no opens, clicks, or purchases to compare.
- Users have one of two languages, Turkish or English. A rule cannot select by language.
- A rule has up to five groups with "or" between them, and up to ten conditions in each group.
- People who bought early in a period and then filled a cart again become a separate segment only when the rule has a single group.
- A rule can use the city, the number of cart additions or purchases, carts left without a purchase, and the amount spent, over the last 1 to 365 days or all time.
- A campaign that is not approved is stored, but there is no page to open it again after the browser is reloaded.
- The metrics describe the messages. There are none for requests, such as the response times of the provider.
- Each open delivery page reads the counts once per second. That is fine for a team, not for thousands of viewers.
- The provider can only recognize a repeat while it remembers the key. The mock keeps its keys in memory, so restarting it in the middle of a campaign could cause a second delivery.
- A message that failed after five attempts cannot be sent again.
- A certain cancellation needs a provider that can void a message by its key. Our mock can; not every real provider does.
- The audience of a scheduled campaign is chosen at the approval. Someone who buys before the send time still gets the reminder. Permissions are checked again when it is sent.
- There is no screen to withdraw a permission. It takes effect when `users.sms_consent` or `users.email_consent` changes, up to the moment just before the request.
- The seed history ends on the day the database is created. If it gets old, `docker compose down -v` followed by `docker compose up` creates it again.
