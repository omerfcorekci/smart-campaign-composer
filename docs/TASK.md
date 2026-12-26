# Task: Smart Campaign Composer

> English translation of the Insider One AI Developer Case Study (2026).
> Source (Turkish): https://claude.ai/artifact/Vdtq1yNTx4buTo9A1jTvmj
>
> This file records the brief as given. Our own choices belong in `DECISIONS.md`, not here.

Build an end-to-end system that uses Claude to turn a campaign request, written by a marketer in natural language, into a target audience plus SMS and email messages, submits them for approval, sends them, and shows their status live.

| | |
|---|---|
| Frontend | Vue.js |
| Backend | Go or PHP |
| LLM | Claude API |
| Deadline | Within 7 days |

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

## Functional requirements

### Audience

- The segment rule produced by Claude is validated in the backend; LLM output is never executed directly as SQL.
- A user who has not given permission for a channel is not messaged on that channel.

### Content

- Content must fit channel limits: SMS at most 160 characters, email subject at most 80 characters.
- Personalization variables such as `{{first_name}}` are supported.

### Sending

- Asynchronous queue, at most 100 messages per second per channel.
- The same message is never sent to the same person twice. The retry strategy is ours to design.

### Tracking

- Live delivery status, plus metrics and health check endpoints.

## AI requirements

The most important part of the case. Calling Claude is not enough; its output has to be made reliable.

- **Validation:** Claude's output must be structured (JSON) and checked in the backend.
- **Testability:** tests must run with a mock LLM, without a real API key.

## Resources

**Claude API key:** the application reads its key from the `ANTHROPIC_API_KEY` variable in the `.env` file, and the repo includes a `.env.example`. A mock LLM can be used during development; trying the real model requires our own API key from the Claude Console.

We also have to prepare:

- **Fake user data:** a seed of a few thousand users. The fields are up to us (for example name, email, phone, city, purchase history, channel permissions).
- **Mock SMS/email provider:** a simple service that imitates a real one. It must occasionally return errors, delays, and 429s, so that retry and rate limit logic can really be tested.

## Technology

Vue.js on the frontend, Go or PHP on the backend. The database, queue, and libraries are our choice.

## Deliverables

- [ ] GitHub or GitLab repository
- [ ] One-command setup with `docker compose up`, including seed data and the mock provider
- [ ] Tests that run with `make test`
- [ ] `README.md`: setup and a short architecture summary
- [ ] `DECISIONS.md`: important decisions and the reasons for them
- [ ] `ai-sessions/`: exports of the Claude sessions (see [Use of AI tools](#use-of-ai-tools))

**Scope note:** a solid core flow is preferred over doing everything. Anything left unfinished only needs to be stated in the README.

## Bonus (optional)

- Scheduled sending
- A/B variants
- Content in the user's language
- CI pipeline

## Use of AI tools

Tools such as Claude Code and Cursor are allowed, even expected. What matters is understanding and owning the generated code.

Exports of **all** working sessions with Claude during the case must be added to the `ai-sessions/` folder (`/export` in Claude Code, a share link on claude.ai). API keys and personal information must be removed before submission.

The records are not scored on how much AI was used. The reviewers want to see how the problem was approached and how AI output was verified.

## Evaluation

| Area | Weight |
|---|---|
| LLM integration | 25% |
| Architecture and decisions | 20% |
| Backend reliability | 20% |
| Frontend | 20% |
| Tests and code quality | 15% |

## Next step

If the project is reviewed positively, there is a 30-minute review meeting to discuss the solution and the decisions behind it. Questions and requests for extra time can be sent to the Insider One team.
