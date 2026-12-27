# Smart Campaign Composer

A marketer writes a campaign brief in natural language. Claude proposes an audience and SMS and email content, a human approves, and the system sends the messages through a queue to a mock provider while a dashboard shows live status.

**Status:** only the project skeleton exists. See [Limitations](#limitations).

## Setup

You need Docker with Compose, and `make` for the tests. Nothing else has to be installed.

```bash
docker compose up
```

Then open http://localhost:3000. The first start applies the migrations and creates 5,000 fake users.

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

The reasons behind the main choices are in [DECISIONS.md](DECISIONS.md).

## Limitations

Not built yet:

- Turning a brief into an audience, and any use of Claude or a mock LLM
- Purchase and cart history in the seed data
- Content generation, editing, and approval
- Sending: queue, rate limit, retries, consent checks, and duplicate protection
- The mock provider's send endpoint and its simulated errors, delays, and 429 responses
- The live dashboard and metrics
- End-to-end browser tests
