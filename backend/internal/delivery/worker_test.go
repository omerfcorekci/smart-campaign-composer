package delivery

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database/dbtest"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/mockprovider"
)

// world is a database with queued messages and a running mock provider.
type world struct {
	t        *testing.T
	pool     *pgxpool.Pool
	provider *mockprovider.Server
	client   *Client
}

// newWorld queues one SMS and one email for each user. outcome gets the number
// of the request, starting at 1.
func newWorld(t *testing.T, users int, outcome func(request int) mockprovider.Outcome) *world {
	t.Helper()
	var requests atomic.Int64
	server := mockprovider.New(func() mockprovider.Outcome { return outcome(int(requests.Add(1))) })
	mux := http.NewServeMux()
	server.Register(mux)
	httpServer := httptest.NewServer(mux)
	t.Cleanup(httpServer.Close)

	ctx := context.Background()
	client, err := NewClient(ctx, httpServer.URL)
	if err != nil {
		t.Fatal(err)
	}
	w := &world{t: t, pool: dbtest.New(t), provider: server, client: client}
	w.exec(`
		INSERT INTO campaigns (brief, rule) VALUES ('brief', '{}')`)
	w.exec(`
		INSERT INTO users (first_name, last_name, email, phone, city, sms_consent, email_consent)
		SELECT 'Can', 'Ak', n || '@example.com', n::text, 'Ankara', true, true FROM generate_series(1, $1::int) n`, users)
	w.exec(`
		INSERT INTO messages (campaign_id, user_id, channel, recipient, subject, body)
		SELECT 1, id, 'sms', phone, '', 'Merhaba' FROM users
		UNION ALL
		SELECT 1, id, 'email', email, 'Konu', 'Merhaba' FROM users`)

	rows, err := w.pool.Query(ctx, "SELECT id, channel FROM messages ORDER BY id")
	if err != nil {
		t.Fatal(err)
	}
	var jobs []river.InsertManyParams
	var id int64
	var channel string
	if _, err := pgx.ForEachRow(rows, []any{&id, &channel}, func() error {
		jobs = append(jobs, NewJob(id, channel, time.Time{}))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.newQueue().InsertMany(ctx, jobs); err != nil {
		t.Fatal(err)
	}
	return w
}

func (w *world) exec(sql string, args ...any) {
	w.t.Helper()
	if _, err := w.pool.Exec(context.Background(), sql, args...); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) newQueue() *river.Client[pgx.Tx] {
	w.t.Helper()
	queue, err := newQueue(w.pool, w.client, 10*time.Millisecond)
	if err != nil {
		w.t.Fatal(err)
	}
	return queue
}

// startWorker runs one worker process until stop is called or the test ends.
func (w *world) startWorker() (stop func()) {
	w.t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	queue := w.newQueue()
	if err := queue.Start(ctx); err != nil {
		w.t.Fatal(err)
	}
	stop = func() {
		cancel()
		<-queue.Stopped()
	}
	w.t.Cleanup(stop)
	return stop
}

func (w *world) waitUntilDone() {
	w.t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	const open = "status IN ('pending', 'sending', 'canceling')"
	for w.count(open) > 0 {
		if time.Now().After(deadline) {
			w.t.Fatalf("%d messages are not finished", w.count(open))
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (w *world) count(condition string) int {
	w.t.Helper()
	var n int
	if err := w.pool.QueryRow(context.Background(), "SELECT count(*) FROM messages WHERE "+condition).Scan(&n); err != nil {
		w.t.Fatal(err)
	}
	return n
}

func accept(int) mockprovider.Outcome { return mockprovider.Outcome{} }

func TestEveryMessageArrivesOnceDespiteFailures(t *testing.T) {
	const users = 60
	w := newWorld(t, users, func(request int) mockprovider.Outcome {
		switch {
		case request == 40:
			return mockprovider.Outcome{Kind: mockprovider.RateLimit, RetryAfter: time.Second}
		case request < 30 && request%3 == 1:
			return mockprovider.Outcome{Kind: mockprovider.Drop}
		case request < 30 && request%3 == 2:
			return mockprovider.Outcome{Kind: mockprovider.Fail}
		}
		return mockprovider.Outcome{}
	})
	for range 3 {
		w.startWorker()
	}
	w.waitUntilDone()

	if sent := w.count("status = 'sent' AND provider_id IS NOT NULL"); sent != 2*users {
		t.Errorf("%d messages are sent, want %d", sent, 2*users)
	}
	repeated := 0
	for channel, stats := range w.provider.Stats() {
		if stats.Delivered != users || stats.SameText != 0 || stats.PeakPerSecond > 100 {
			t.Errorf("%s: %+v, want %d deliveries, no repeated text, and at most 100 per second", channel, stats, users)
		}
		repeated += stats.Repeated
	}
	if repeated != 10 {
		t.Errorf("the provider recognized %d repeats, want one for each of the 10 lost answers", repeated)
	}
}

func TestCrashedWorkerDoesNotCauseASecondDelivery(t *testing.T) {
	w := newWorld(t, 1, accept)
	// The worker got its message accepted and died before it could store that.
	var key string
	if err := w.pool.QueryRow(context.Background(), "SELECT idempotency_key::text FROM messages WHERE channel = 'sms'").Scan(&key); err != nil {
		t.Fatal(err)
	}
	if _, err := w.client.Send(context.Background(), key, mockprovider.Message{Channel: "sms", To: "1", Body: "Merhaba"}); err != nil {
		t.Fatal(err)
	}
	w.exec("UPDATE river_job SET state = 'running', attempt = 1, attempted_at = now() - interval '2 minutes', attempted_by = '{dead}' WHERE queue = 'sms'")

	w.startWorker()
	w.waitUntilDone()
	if got := w.provider.Stats()["sms"]; got.Delivered != 1 || got.Repeated != 1 {
		t.Errorf("sms: %+v, want one delivery and one recognized repeat", got)
	}
}

func TestPermissionWithdrawnAfterApproval(t *testing.T) {
	w := newWorld(t, 5, accept)
	limiter := NewLimiter(w.pool)
	if err := limiter.Pause(context.Background(), "sms", time.Second); err != nil {
		t.Fatal(err)
	}
	w.startWorker()
	time.Sleep(300 * time.Millisecond) // the jobs are now waiting for their turn
	w.exec("UPDATE users SET sms_consent = false WHERE phone IN ('1', '2')")
	w.waitUntilDone()

	if skipped := w.count("status = 'skipped' AND channel = 'sms' AND recipient IN ('1', '2')"); skipped != 2 {
		t.Errorf("%d messages are skipped, want 2", skipped)
	}
	stats := w.provider.Stats()
	if stats["sms"].Requests != 3 || stats["email"].Delivered != 5 {
		t.Errorf("stats = %+v, want 3 SMS requests and all 5 emails", stats)
	}
}

func TestRetryAfterPausesTheChannelAndCostsNoAttempt(t *testing.T) {
	w := newWorld(t, 1, func(request int) mockprovider.Outcome {
		switch request {
		case 1:
			return mockprovider.Outcome{Kind: mockprovider.RateLimit, RetryAfter: time.Second}
		case 2:
			return mockprovider.Outcome{Kind: mockprovider.RateLimitDate, RetryAfter: 2 * time.Second}
		}
		return mockprovider.Outcome{}
	})
	w.exec("DELETE FROM river_job WHERE queue = 'email'")
	w.exec("DELETE FROM messages WHERE channel = 'email'")
	start := time.Now()
	w.startWorker()
	w.waitUntilDone()

	// The date has no fractions of a second, so its 2 seconds can be just over 1.
	if took := time.Since(start); took < 2*time.Second {
		t.Errorf("sent after %s, want at least 2s", took)
	}
	if w.count("status = 'sent' AND attempts = 1") != 1 {
		t.Error("the message is not sent on its first counted attempt")
	}
}

func TestGivesUpAfterFiveFailures(t *testing.T) {
	w := newWorld(t, 1, func(int) mockprovider.Outcome { return mockprovider.Outcome{Kind: mockprovider.Fail} })
	w.startWorker()
	w.waitUntilDone()
	if w.count("status = 'failed' AND attempts = 5 AND last_error LIKE 'Gave up%'") != 2 {
		t.Error("the messages did not fail after 5 attempts")
	}
	if got := w.provider.Stats()["sms"].Requests; got != 5 {
		t.Errorf("%d SMS requests, want 5", got)
	}
}

func TestRejectedMessageIsNotRetried(t *testing.T) {
	w := newWorld(t, 1, accept)
	w.exec("UPDATE messages SET body = repeat('a', 161) WHERE channel = 'sms'")
	w.startWorker()
	w.waitUntilDone()
	if w.count("status = 'failed' AND channel = 'sms' AND attempts = 1") != 1 {
		t.Error("the rejected SMS did not fail on its first attempt")
	}
}

func TestShutdownLosesAndRepeatsNothing(t *testing.T) {
	const users = 120 // more than one worker process takes at once
	w := newWorld(t, users, func(int) mockprovider.Outcome { return mockprovider.Outcome{Delay: 150 * time.Millisecond} })
	stop := w.startWorker()
	time.Sleep(300 * time.Millisecond)
	stop()
	if w.count("status IN ('pending', 'sending')") == 0 {
		t.Fatal("everything was sent before the shutdown, so this proves nothing")
	}

	w.startWorker()
	w.waitUntilDone()
	for channel, stats := range w.provider.Stats() {
		if stats.Delivered != users || stats.SameText != 0 {
			t.Errorf("%s: %+v, want %d deliveries without a repeated text", channel, stats, users)
		}
	}
}

func TestScheduledMessageWaits(t *testing.T) {
	w := newWorld(t, 1, accept)
	sendAt := time.Now().Add(1500 * time.Millisecond)
	w.exec("UPDATE river_job SET state = 'scheduled', scheduled_at = $1", sendAt)
	w.startWorker()
	time.Sleep(time.Until(sendAt) - 200*time.Millisecond)
	if got := w.provider.Stats()["sms"].Requests; got != 0 {
		t.Errorf("%d requests before the send time", got)
	}
	w.waitUntilDone()
	if w.count("status = 'sent'") != 2 {
		t.Error("the messages were not sent after the send time")
	}
}

func TestCanceledMessageIsNotSent(t *testing.T) {
	w := newWorld(t, 3, accept)
	w.exec("UPDATE messages SET status = 'canceled' WHERE channel = 'sms'")
	w.startWorker()
	w.waitUntilDone()
	if stats := w.provider.Stats(); stats["sms"].Requests != 0 || stats["email"].Delivered != 3 {
		t.Errorf("stats = %+v, want no SMS and 3 emails", stats)
	}
	if w.count("status = 'canceled'") != 3 {
		t.Error("the canceled messages changed")
	}
}

// cancel does what the API does when a person cancels the campaign.
func (w *world) cancel() Canceled {
	w.t.Helper()
	var canceled Canceled
	err := pgx.BeginFunc(context.Background(), w.pool, func(tx pgx.Tx) (err error) {
		canceled, err = Cancel(context.Background(), tx, w.newQueue(), 1)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return canceled
}

func (w *world) waitForRequests(n int) {
	w.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for w.provider.Stats()["sms"].Requests < n {
		if time.Now().After(deadline) {
			w.t.Fatal("the provider got too few requests")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestCancelStopsARequestOnTheWay(t *testing.T) {
	w := newWorld(t, 1, func(int) mockprovider.Outcome { return mockprovider.Outcome{Delay: time.Second} })
	w.exec("DELETE FROM river_job WHERE queue = 'email'")
	w.exec("DELETE FROM messages WHERE channel = 'email'")
	w.startWorker()
	w.waitForRequests(1)
	if got := w.cancel(); got != (Canceled{Checking: 1}) {
		t.Errorf("canceled = %+v, want one message to check", got)
	}
	w.waitUntilDone()
	time.Sleep(1200 * time.Millisecond) // the request has its answer now
	if w.count("status = 'canceled'") != 1 || w.provider.Stats()["sms"].Delivered != 0 {
		t.Errorf("stats = %+v; want a canceled message that was not delivered", w.provider.Stats()["sms"])
	}
}

func TestCancelFindsOutThatAMessageArrived(t *testing.T) {
	w := newWorld(t, 1, func(int) mockprovider.Outcome { return mockprovider.Outcome{Kind: mockprovider.Drop} })
	w.exec("DELETE FROM river_job WHERE queue = 'email'")
	w.exec("DELETE FROM messages WHERE channel = 'email'")
	w.startWorker()
	w.waitForRequests(1) // delivered, but the answer is lost
	w.cancel()
	w.waitUntilDone()
	if w.count("status = 'sent' AND provider_id IS NOT NULL") != 1 || w.provider.Stats()["sms"].Delivered != 1 {
		t.Error("the delivered message is not marked as sent")
	}
}

// After a cancellation in the middle of chaos, our numbers and the provider's
// must agree exactly, and nothing may arrive any more.
func TestCancelLeavesNoDoubt(t *testing.T) {
	const users = 200
	w := newWorld(t, users, func(request int) mockprovider.Outcome {
		outcome := mockprovider.Outcome{Delay: time.Duration(request%7) * 40 * time.Millisecond}
		switch request % 5 {
		case 0:
			outcome.Kind = mockprovider.Drop
		case 1:
			outcome.Kind = mockprovider.Fail
		}
		return outcome
	})
	w.startWorker()
	w.startWorker()
	w.waitForRequests(60)
	canceled := w.cancel()
	w.waitUntilDone()
	if canceled.Canceled == 0 || canceled.Checking == 0 {
		t.Fatalf("canceled = %+v, so this proves nothing", canceled)
	}

	for range 2 {
		stats := w.provider.Stats()
		for _, channel := range Channels {
			sent := w.count("status = 'sent' AND channel = '" + channel + "'")
			if sent != stats[channel].Delivered || stats[channel].SameText != 0 {
				t.Errorf("%s: we say %d were sent, the provider delivered %d", channel, sent, stats[channel].Delivered)
			}
		}
		time.Sleep(time.Second) // enough for a late request to arrive
	}
	if n := w.count("status NOT IN ('sent', 'canceled')"); n != 0 {
		t.Errorf("%d messages have another status", n)
	}
}

func TestGivingUpLeavesNoDoubt(t *testing.T) {
	// The first request delivers the message, and no answer ever arrives.
	w := newWorld(t, 1, func(int) mockprovider.Outcome { return mockprovider.Outcome{Kind: mockprovider.Drop} })
	w.startWorker()
	w.waitUntilDone()
	if w.count("status = 'sent' AND attempts = 5") != 2 {
		t.Error("the delivered messages are not marked as sent")
	}
}
