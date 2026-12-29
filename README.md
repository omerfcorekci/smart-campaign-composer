# Smart Campaign Composer

A marketer writes a campaign brief in natural language. Claude proposes an audience and SMS and email content, a human approves, and the system sends the messages through a queue to a mock provider while a dashboard shows live status.

**Status:** the whole flow works, from the brief to the live delivery status, with a mock language model. The real Claude API is not connected yet. See [Limitations](#limitations).

## Setup

You need Docker with Compose, and `make` for the tests. Nothing else has to be installed.

```bash
docker compose up
```

Then open http://localhost:3000. The first start applies the migrations and creates 5,000 fake users with 180 days of cart and purchase history.

Run all tests:

```bash
make test
```

This runs the Go tests with the race detector against a real PostgreSQL, the frontend tests, and Playwright tests that use the whole app in a browser. `make test-backend`, `make test-frontend`, and `make test-e2e` run one part. The first run downloads the images and a headless browser.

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
2. The backend accepts only known condition types, fields, and operators, and rejects everything else.
3. The rule becomes a SQL filter made of fixed text and bound parameters, and the matching users are counted per channel permission.

"Added to the cart but did not buy in the last 30 days" leaves out people who bought early in that period and then filled a cart again. The backend derives them from the validated rule as a separate segment, and the marketer picks which segment the campaign is for.

For the chosen segment, the model then writes the SMS and the email. The API streams the text to the browser as Server-Sent Events and checks the finished answer:

- At most 160 characters for the SMS and 80 for the email subject, counted with the longest value of each variable, so a text cannot fit "Can" but break for "Abdulkadir".
- Only the variables `{{first_name}}`, `{{last_name}}`, and `{{city}}`, and no control characters.

If the text breaks a rule, the model gets one chance to correct it. If that fails too, the marketer sees the text with its problems. Only valid text is stored, and an edit goes through the same checks.

### Approval and sending

An approval contains the text the person saw. In one transaction, the backend compares it with the stored text, freezes the recipients, writes one row per person and channel to `messages`, and adds a River job for each. Approving twice changes nothing.

For each job, a worker waits for a free slot, reads the message and the person's current permission, sends, and stores the result:

| Situation | What happens |
|---|---|
| Permission withdrawn after the approval | The message becomes `skipped` |
| 429 | The whole channel pauses for the `Retry-After` time, in seconds or as a date. No attempt is used up |
| 5xx, timeout, or a lost connection | New attempts after about 1, 2, 4, and 8 seconds, then `failed` |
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

- The real Claude API. The app always uses a mock that looks for a few Turkish keywords and does not understand a brief
- Measuring how correct the generated rules are

Known limits of what exists:

- A segment is a flat list of conditions that must all match, so "A or B" across different conditions cannot be expressed.
- A rule can use the city, the number of cart additions or purchases, carts left without a purchase, and the amount spent, over the last 1 to 365 days or all time.
- A campaign that is not approved is stored, but there is no page to open it again after the browser is reloaded.
- The metrics describe the messages. There are none for requests, such as the response times of the provider.
- Each open delivery page reads the counts once per second. That is fine for a team, not for thousands of viewers.
- The provider can only recognize a repeat while it remembers the key. The mock keeps its keys in memory, so restarting it in the middle of a campaign could cause a second delivery.
- A message that failed after five attempts cannot be sent again. If its last answer was lost, it may have been delivered; the stored error says so.
- There is no screen to withdraw a permission. It takes effect when `users.sms_consent` or `users.email_consent` changes, up to the moment just before the request.
- The seed history ends on the day the database is created. If it gets old, `docker compose down -v` followed by `docker compose up` creates it again.
