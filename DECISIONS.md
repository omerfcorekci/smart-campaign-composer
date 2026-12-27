# Decisions

Important technical decisions, with the alternatives considered and the reasons.

## 1. React for the frontend

**Date:** 2026-12-27

**Context:** The case page names Vue.js, while the more detailed case email leaves the frontend framework to us. Where the two differ, we follow the email (see [docs/TASK.md](docs/TASK.md)).

**Choice:** React.

**Alternatives:** Vue 3, which would match both sources, and Svelte.

**Reason:** I have prior experience with React.

## 2. PostgreSQL as both database and send queue

**Date:** 2026-12-27

**Context:** Approving a campaign must create the messages to send, and several workers then send them asynchronously. The approval and the queue have to agree with each other.

**Choice:** PostgreSQL is the database, and its `messages` table is also the send queue. There is no separate queue service.

**Alternatives:**

- Database: MySQL, which would also work, and SQLite, which is weak when the API and the workers write at the same time.
- Queue: Redis with Asynq or a PostgreSQL job library such as River, which both come with retries built in, and RabbitMQ or Kafka, which are heavy for this volume.

**Trade-off:** We write and test the claiming, locking, and retry code ourselves.

**Reason:** If the campaign approval and the send queue lived in separate services, I would also have to check that their data stays correct. I preferred to keep both in PostgreSQL.

## 3. Server-Sent Events for live updates

**Date:** 2026-12-27

**Context:** The browser shows two live streams: the content Claude generates and the delivery status on the dashboard.

**Choice:** Server-Sent Events (SSE).

**Alternatives:** WebSocket, which allows traffic in both directions, and polling, which is simpler but does not suit content that streams to the screen.

**Reason:** We want to send data to users in real time, and it flows mostly from the server to the user, so SSE makes more sense than WebSocket.

## 4. Go for the backend

**Date:** 2026-12-26

**Context:** The brief allows Go or PHP for the backend.

**Choice:** Go.

**Alternatives:** PHP.

**Reason:** Both languages would meet the performance needs. From my research, though, the project has to run several workers concurrently, manage requests to external services, and provide live data streams, and I expected Go's goroutines, channels, and context to make these processes easier for me to manage. I had also never built a project in Go and wanted to gain that experience here.

## 5. `net/http` for the HTTP API

**Date:** 2026-12-27

**Context:** The Go backend needs a router for a small number of endpoints.

**Choice:** The standard library, `net/http`, without a web framework.

**Alternatives:** `chi`, a small router, and `gin`, a larger framework.

**Reason:** It is enough for our current number of endpoints and our needs.
