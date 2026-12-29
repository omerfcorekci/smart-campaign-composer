# Smart Campaign Composer Requirements

Build an end-to-end system that uses Claude to turn a campaign request, written by a marketer in natural language, into a target audience plus SMS and email messages, submits them for approval, sends them, and shows their status live.

## Business context

Preparing a campaign means defining the audience, writing copy for each channel, and respecting character limits. The marketer only writes what they want, Claude proposes the rest, and a human makes the final decision.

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

Calling Claude is not enough; its output has to be made reliable.

- **Validation:** Claude's output must be structured (JSON) and checked in the backend.
- **Untrusted input:** the brief is treated as untrusted user input (prompt injection), and we explain how this is handled.
- **Measured correctness:** show how the correctness of the generated rule and content is measured, for example with a small eval set of sample briefs and expected results.
- **Testability:** tests must run with a mock LLM, without a real API key.

Trying the real Claude API is entirely optional. If we do, the README must say so and include evidence (outputs, logs, or the relevant part of a session record).

## Resources

**Claude API key:** the application reads its key from the `ANTHROPIC_API_KEY` variable in the `.env` file, and the repo includes a `.env.example`. Without a key, the application works end to end with a mock LLM. Trying the real model requires our own API key from the Claude Console.

We also have to prepare:

- **Fake user data:** a seed of a few thousand users. The fields are up to us (for example name, email, phone, city, purchase history, channel permissions).
- **Mock SMS/email provider:** a simple service that imitates a real one. It must occasionally return errors, delays, and 429s, so that retry and rate limit logic can really be tested. 429 responses carry a `Retry-After` header, which may be in seconds or in HTTP date format.

## Optional features

- Scheduled sending
- A/B variants
- Content in the user's language
- CI pipeline
