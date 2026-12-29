# Decisions

Important technical decisions, with the alternatives considered and the reasons.

## 1. React for the frontend

**Date:** 2026-12-27

**Choice:** React.

**Alternatives:** Vue 3 and Svelte.

**Reason:** I have prior experience with React.

## 2. PostgreSQL as both database and send queue

**Date:** 2026-12-27

**Update:** [Decision 7](#7-river-as-the-queue-library) replaces the queue code we planned to write ourselves with River. PostgreSQL stays both the database and the queue.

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

**Choice:** Go.

**Alternatives:** PHP.

**Reason:** Both languages would meet the performance needs. From my research, though, the project has to run several workers concurrently, manage requests to external services, and provide live data streams, and I expected Go's goroutines, channels, and context to make these processes easier for me to manage. I had also never built a project in Go and wanted to gain that experience here.

## 5. `net/http` for the HTTP API

**Date:** 2026-12-27

**Context:** The Go backend needs a router for a small number of endpoints.

**Choice:** The standard library, `net/http`, without a web framework.

**Alternatives:** `chi`, a small router, and `gin`, a larger framework.

**Reason:** It is enough for our current number of endpoints and our needs.

## 6. `pgx` with handwritten SQL

**Date:** 2026-12-27

**Context:** The backend runs both static queries and segment queries that are built from the validated rule at runtime.

**Choice:** `pgx` with handwritten SQL.

**Alternatives:**

- `sqlc`, which generates typed Go code from static SQL.
- GORM, which puts an ORM between the code and the SQL.

**Reason:** I especially want transaction management and the dynamic segment queries to be clearly visible. I did not think it was right to rule out `sqlc` completely because it does not suit dynamic queries, since we could use it alongside `pgx` for the static ones. For now `pgx` is enough, and it avoids adding a code generation step.

## 7. River as the queue library

**Date:** 2026-12-27

**Context:** Decision 2 keeps the queue in PostgreSQL but had us write the claiming, locking, and retry code ourselves. River is a Go job queue that runs on PostgreSQL.

**Choice:** River runs the send jobs. Approval inserts the `messages` rows and their River jobs in one transaction. A job carries only the message ID; the `messages` table holds the content, the delivery status, and the rule of one message per person and channel.

**Alternatives:** Our own queue on the `messages` table, as first planned in decision 2, and Redis with Asynq.

**Trade-offs:** River does not cover all requirements, so these stay our job:

- The limit of 100 messages per second per channel is our own limiter in PostgreSQL. We found no rate limit in River, and its global concurrency limits are a paid feature.
- A job left behind by a crashed worker is rescued after one hour by default, so we shorten that time. A rescued job can run twice, so every send attempt uses the same idempotency key.
- River allows 25 attempts by default; we allow 5. A 429 pauses the whole channel for the `Retry-After` time without using up an attempt.
- River deletes completed jobs after 24 hours by default, so delivery history is read from `messages`, never from River's tables.

**Reason:** At first, because we would keep the send records in PostgreSQL anyway, I thought that using the same table as the queue would be the simpler solution. As I got into the details, I realized that a worker crashing in the middle of a job, putting unfinished jobs back into the queue, and managing retries would bring a serious amount of development and testing.

What changed my mind is that River runs on PostgreSQL and lets me add the send jobs to the queue in the same transaction as the campaign approval. That way I could keep the data consistency of my first choice and spend my time on the problems that are specific to this project.

## 8. Cart and purchase history as events

**Date:** 2026-12-27

**Context:** Briefs such as "added a product to the cart in the last 30 days but did not buy" need each user's cart and purchase history.

**Choice:** An event table with one row per cart addition or purchase.

**Alternatives:** Summary columns on the user, such as the last cart date and the last purchase date. The queries would be simpler, but they could not answer how many times or for how much someone bought in a given period.

**Trade-off:** The segment queries are longer, because they count or sum events per user.

**Reason:** I do not want a lack of available data to limit the segmentation rules the LLM can produce.

## 9. Segment rules as groups with "or" between them

**Date:** 2026-12-30

**Context:** A rule used to be one list of conditions that all had to match. In the first eval, a brief that asked for users in Ankara *or* recent buyers became a rule for people who are both: 125 users instead of 1,485.

**Choice:** A rule is a list of groups. A user is in the audience when they match every condition of at least one group.

**Alternatives:**

- Keep the single list, and refuse such briefs or show a warning.
- Conditions nested to any depth. Claude's structured outputs do not support recursive schemas, and two levels can already express every combination of "and" and "or".

**Trade-off:** A condition that applies to several groups, such as a shared city, has to be repeated in each of them.

**Reason:** The system should be able to build an audience for sensible "or" briefs.

## 10. A cancellation leaves no doubt

**Date:** 2026-12-30

**Context:** A message can be on its way to the provider when a person cancels the campaign. In a test, 5 of 329 delivered emails were shown as canceled, because their answers had been lost.

**Choice:** Mark a message as `sending` before its first request. A cancellation stops unmarked messages at once, and asks the provider to void the marked ones. The provider's answer decides whether such a message is sent or canceled.

**Alternatives:**

- Allow a cancellation only before the sending starts. That is certain too, but a wrong campaign could not be stopped midway.
- Keep the doubt and show a note that a canceled message may have arrived, as before.

**Trade-off:** One more database write per attempt, and a provider that can void a message by its idempotency key.

**Reason:** When someone clicks the cancel button, the campaign should be canceled for certain at that moment. I do not want any uncertainty.

## 11. Send times follow the server clock

**Date:** 2026-12-30

**Context:** A scheduled campaign needs a time. The first version used the clock and the time zone of the marketer's browser.

**Choice:** The marketer enters a wall clock time in Istanbul. The server turns it into a moment and decides, by its own clock, whether it is in the future. The page shows the server's current time next to the field.

**Alternatives:** The browser's clock and time zone, as before, or the time zone of each recipient.

**Reason:** The time should come from a more reliable source than the marketer's browser, because the date on that computer could be wrong.

## 12. A real PostgreSQL in the tests

**Date:** 2026-12-27

**Context:** Much of the behavior that matters most, such as approving once or sharing one rate limit, depends on how the database handles several requests at the same time.

**Choice:** Tests that touch the database run against a real PostgreSQL in a container. Each test gets its own database.

**Alternatives:** A mock database, which is faster and needs no container.

**Trade-off:** The tests take somewhat longer.

**Reason:** The scenario I was most worried about was two approval requests for the same campaign arriving at the same time, where both read the campaign as not approved yet and try to create the same send records.

With a mock database, I would define the behavior of transactions, row locks, and unique constraints myself, so the tests could pass even if one of my assumptions was wrong.

That is why I preferred a real PostgreSQL, especially for the integration tests about concurrency and data consistency. I saw the somewhat longer test runs as an acceptable cost for catching this kind of error.

## 13. The audience of a scheduled campaign is fixed at the approval

**Date:** 2026-12-30

**Context:** Between the approval and the send time, people can buy something, move, or sign up, so the same rule could select other people later.

**Choice:** The approval fixes the list of recipients. Only permissions are checked again when a message is sent.

**Alternatives:**

- Select the audience again at the send time. It would be up to date, but could include people nobody has seen, and the number could change.
- Fix the list, and leave out those who no longer match the rule at the send time.

**Trade-off:** Someone who buys before the send time still gets the reminder.

**Reason:** The list should not change in the meantime, and it should be known for certain who the campaign is sent to.

## 14. No approval while a language has no text

**Date:** 2026-12-30

**Context:** The audience of a campaign can read different languages, and a text can be missing for one of them.

**Choice:** The backend refuses the approval. The message says how many people would get nothing, and which text is missing.

**Alternatives:** Send the Turkish text to everyone without one of their own, or leave these people out.

**Reason:** What was asked for would not happen exactly as intended, so the person who approves needs to know about it.

## 15. Earlier buyers are their own segment

**Date:** 2026-12-30

**Context:** "Added to the cart but did not buy in the last 30 days" leaves out people who bought early in that period and then filled a cart again.

**Choice:** Show them as a separate segment next to the main audience, and let the marketer pick which one the campaign is for.

**Alternatives:** Add them to the main audience, or leave them out without saying so.

**Reason:** I thought that the behavior of these users could represent a different purchase intent. For example, someone who bought something 20 days ago, but added a product to the cart again yesterday, is still a potential customer.
