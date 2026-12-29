# Smart Campaign Composer

A marketer writes a campaign brief in natural language. Claude proposes an audience and SMS and email content, a human approves, and the system sends the messages through a queue to a mock provider while a dashboard shows live status.

**Status:** a brief can be turned into an audience and into SMS and email text with a mock language model. Approval and sending are not built yet. See [Limitations](#limitations).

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

## Architecture

| Service | Role |
|---|---|
| `web` | React app served by nginx, which also forwards `/api/` to the API |
| `api` | Go HTTP API |
| `worker` | Go process that will send approved messages |
| `provider` | Mock SMS and email provider; nothing reaches a real person |
| `migrate` | Applies the migrations, adds the seed data, and exits |
| `postgres` | Database, and later also the send queue |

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

The reasons behind the main choices are in [DECISIONS.md](DECISIONS.md).

## Limitations

Not built yet:

- The real Claude API. The app always uses a mock that looks for a few Turkish keywords and does not understand a brief
- Measuring how correct the generated rules are
- Approval
- Sending: queue, rate limit, retries, consent checks, and duplicate protection
- The mock provider's send endpoint and its simulated errors, delays, and 429 responses
- The live dashboard and metrics
- End-to-end browser tests

Known limits of what exists:

- A segment is a flat list of conditions that must all match, so "A or B" across different conditions cannot be expressed.
- A rule can use the city, the number of cart additions or purchases, carts left without a purchase, and the amount spent, over the last 1 to 365 days or all time.
- A campaign is stored, but there is no page to open it again after the browser is reloaded.
- The seed history ends on the day the database is created. If it gets old, `docker compose down -v` followed by `docker compose up` creates it again.
