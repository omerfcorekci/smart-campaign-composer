package campaign_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/campaign"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/content"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/delivery"
)

// readyToApprove returns a campaign for Ankara with stored text. Can allows both
// channels, Ece only email, Efe none, and Ali lives elsewhere.
func readyToApprove(t *testing.T) (*campaign.Service, *pgxpool.Pool, int64) {
	t.Helper()
	service, pool, id := setup(t, &scriptedLLM{})
	_, err := pool.Exec(context.Background(), `
		DELETE FROM users;
		INSERT INTO users (first_name, last_name, email, phone, city, sms_consent, email_consent)
		VALUES ('Can', 'Ak', 'can@example.com', '1', 'Ankara',   true,  true),
		       ('Ece', 'Ak', 'ece@example.com', '2', 'Ankara',   false, true),
		       ('Efe', 'Ak', 'efe@example.com', '3', 'Ankara',   false, false),
		       ('Ali', 'Ak', 'ali@example.com', '4', 'İstanbul', true,  true)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SaveContent(context.Background(), id, turkish, good); err != nil {
		t.Fatal(err)
	}
	return service, pool, id
}

// now approves a Turkish text for sending right away.
func now(text content.Content) campaign.ApprovalRequest {
	return campaign.ApprovalRequest{Texts: texts(text)}
}

func texts(text content.Content) []campaign.Text {
	return []campaign.Text{{Version: turkish, Content: text}}
}

func count(t *testing.T, pool *pgxpool.Pool, query string) int {
	t.Helper()
	var n int
	if err := pool.QueryRow(context.Background(), query).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestApproveQueuesOneMessagePerPersonAndAllowedChannel(t *testing.T) {
	service, pool, id := readyToApprove(t)
	approval, err := service.Approve(context.Background(), id, now(good))
	if err != nil {
		t.Fatal(err)
	}
	if want := (campaign.Approval{SMS: 1, Email: 2}); approval != want {
		t.Errorf("approval = %+v, want %+v", approval, want)
	}

	rows, err := pool.Query(context.Background(), `
		SELECT m.channel || '|' || m.recipient || '|' || m.subject || '|' || m.body || '|' || j.queue
		FROM messages m JOIN river_job j ON (j.args->>'message_id')::bigint = m.id
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		got = append(got, line)
	}
	want := []string{"email|can@example.com|Konu|Metin|email", "email|ece@example.com|Konu|Metin|email", "sms|1||Merhaba Can|sms"}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] || got[2] != want[2] {
		t.Errorf("queued %q, want %q", got, want)
	}
}

func TestApproveManyTimesAtOnceQueuesOnce(t *testing.T) {
	service, pool, id := readyToApprove(t)
	want := campaign.Approval{SMS: 1, Email: 2}
	var group sync.WaitGroup
	for range 20 {
		group.Go(func() {
			approval, err := service.Approve(context.Background(), id, now(good))
			if err != nil || approval != want {
				t.Errorf("approval = %+v, err = %v; want %+v", approval, err, want)
			}
		})
	}
	group.Wait()
	messages, jobs := count(t, pool, "SELECT count(*) FROM messages"), count(t, pool, "SELECT count(*) FROM river_job")
	if messages != 3 || jobs != 3 {
		t.Errorf("%d messages and %d jobs, want 3 and 3", messages, jobs)
	}
}

func TestApproveSendsNothingWhenItFails(t *testing.T) {
	other := good
	other.SMS = "Başka metin"
	tests := map[string]struct {
		change string // SQL that runs before the approval
		seen   content.Content
		want   error
	}{
		"another text was shown": {"", other, campaign.ErrContentChanged},
		"no text yet":            {"DELETE FROM campaign_texts", good, campaign.ErrContentChanged},
		"nobody allows messages": {"UPDATE users SET sms_consent = false, email_consent = false", good, campaign.ErrNoRecipients},
		"the queue is broken":    {"ALTER TABLE river_job RENAME TO river_job_gone", good, nil},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			service, pool, id := readyToApprove(t)
			if _, err := pool.Exec(context.Background(), tt.change); err != nil {
				t.Fatal(err)
			}
			_, err := service.Approve(context.Background(), id, now(tt.seen))
			if err == nil || (tt.want != nil && !errors.Is(err, tt.want)) {
				t.Errorf("err = %v, want %v", err, tt.want)
			}
			if n := count(t, pool, "SELECT count(*) FROM messages"); n != 0 {
				t.Errorf("%d messages, want 0", n)
			}
			if n := count(t, pool, "SELECT count(approved_at) FROM campaigns"); n != 0 {
				t.Error("the campaign is approved")
			}
		})
	}
}

func TestApproveChecksTheTextAgain(t *testing.T) {
	service, pool, id := readyToApprove(t)
	text := good
	text.EmailSubject = "{{first_name}}"
	if err := service.SaveContent(context.Background(), id, turkish, text); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), "UPDATE users SET first_name = repeat('a', 81) WHERE first_name = 'Can'"); err != nil {
		t.Fatal(err)
	}
	var invalid *content.InvalidError
	if _, err := service.Approve(context.Background(), id, now(text)); !errors.As(err, &invalid) {
		t.Errorf("err = %v, want a content.InvalidError", err)
	}
}

func TestApprovedTextCannotChange(t *testing.T) {
	service, pool, id := readyToApprove(t)
	if _, err := service.Approve(context.Background(), id, now(good)); err != nil {
		t.Fatal(err)
	}
	other := good
	other.SMS = "Başka metin"
	if err := service.SaveContent(context.Background(), id, turkish, other); !errors.Is(err, campaign.ErrApproved) {
		t.Errorf("save: err = %v, want ErrApproved", err)
	}
	if _, err := service.WriteContent(context.Background(), id, turkish, nil); !errors.Is(err, campaign.ErrApproved) {
		t.Errorf("write: err = %v, want ErrApproved", err)
	}
	if got := stored(t, pool, id); *got != good {
		t.Errorf("stored %+v, want the approved text", got)
	}
}

// "A or B" must not weaken the condition that comes before the rule.
func TestApproveRespectsPermissionsInEveryGroup(t *testing.T) {
	service, pool, _ := readyToApprove(t)
	created, err := service.Create(context.Background(), "brief", []byte(`{"any_of":[
		{"all_of":[{"type":"city","operator":"in","cities":["İstanbul"]}]},
		{"all_of":[{"type":"city","operator":"in","cities":["Ankara"]}]}
	],"unsupported":[]}`))
	if err != nil {
		t.Fatal(err)
	}
	if err := service.SaveContent(context.Background(), created.ID, turkish, good); err != nil {
		t.Fatal(err)
	}
	approval, err := service.Approve(context.Background(), created.ID, now(good))
	if want := (campaign.Approval{SMS: 2, Email: 3}); err != nil || approval != want {
		t.Errorf("approval = %+v, err = %v; want %+v", approval, err, want)
	}
	if n := count(t, pool, "SELECT count(*) FROM messages m JOIN users u ON u.id = m.user_id WHERE u.first_name = 'Efe'"); n != 0 {
		t.Errorf("%d messages for a person without permissions", n)
	}
}

func TestApproveForLater(t *testing.T) {
	service, pool, id := readyToApprove(t)
	inTwoDays := time.Now().Add(48 * time.Hour).In(istanbul).Truncate(time.Minute)
	request := campaign.ApprovalRequest{Texts: texts(good), SendAt: inTwoDays.Format(campaign.SendAtFormat)}
	for range 2 { // repeating it changes nothing
		approval, err := service.Approve(context.Background(), id, request)
		if err != nil || approval.SMS != 1 || approval.Email != 2 || approval.SendAt == nil || !approval.SendAt.Equal(inTwoDays) {
			t.Fatalf("approval = %+v, err = %v; want it for %s", approval, err, inTwoDays)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM river_job WHERE state = 'scheduled' AND scheduled_at > now() + interval '47 hours'"); n != 3 {
		t.Errorf("%d jobs wait for the send time, want 3", n)
	}
	// Another time is another decision, and the campaign is already approved.
	if _, err := service.Approve(context.Background(), id, now(good)); !errors.Is(err, campaign.ErrApproved) {
		t.Errorf("err = %v, want ErrApproved", err)
	}
}

func TestApproveRefusesABadTime(t *testing.T) {
	service, pool, id := readyToApprove(t)
	clock := func(d time.Duration) string { return time.Now().Add(d).In(istanbul).Format(campaign.SendAtFormat) }
	for name, sendAt := range map[string]string{
		"past":    clock(-2 * time.Minute),
		"too far": clock(91 * 24 * time.Hour),
		// Two hours ahead on a clock in UTC is an hour ago in Istanbul.
		"another time zone": time.Now().UTC().Add(2 * time.Hour).Format(campaign.SendAtFormat),
		"not a time":        "tomorrow",
		"a moment":          "2027-01-02T09:00:00Z", // we take a wall clock only
	} {
		request := campaign.ApprovalRequest{Texts: texts(good), SendAt: sendAt}
		if _, err := service.Approve(context.Background(), id, request); !errors.Is(err, campaign.ErrSendTime) {
			t.Errorf("%s: err = %v, want ErrSendTime", name, err)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM messages"); n != 0 {
		t.Errorf("%d messages, want 0", n)
	}
}

func TestCancelStopsOnlyWhatIsNotSent(t *testing.T) {
	service, pool, id := readyToApprove(t)
	if _, err := service.Cancel(context.Background(), id); !errors.Is(err, campaign.ErrNotApproved) {
		t.Errorf("err = %v, want ErrNotApproved", err)
	}
	if _, err := service.Cancel(context.Background(), id+1); !errors.Is(err, campaign.ErrNotFound) {
		t.Errorf("err = %v, want ErrNotFound", err)
	}
	if _, err := service.Approve(context.Background(), id, now(good)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `
		UPDATE messages SET status = 'sent' WHERE channel = 'sms';
		UPDATE messages SET status = 'sending' WHERE recipient = 'ece@example.com'`); err != nil {
		t.Fatal(err)
	}
	for _, want := range []delivery.Canceled{{Canceled: 1, Checking: 1}, {}} { // canceling again finds nothing
		if canceled, err := service.Cancel(context.Background(), id); err != nil || canceled != want {
			t.Errorf("canceled = %+v, err = %v; want %+v", canceled, err, want)
		}
	}
	if n := count(t, pool, "SELECT count(*) FROM messages WHERE status = 'sent'"); n != 1 {
		t.Errorf("%d messages are still marked as sent, want 1", n)
	}
	if n := count(t, pool, "SELECT count(*) FROM river_job WHERE kind = 'void_message' AND queue = 'cancellations'"); n != 1 {
		t.Errorf("%d checks are queued, want 1 for the message on the way", n)
	}
}

func TestEveryoneGetsTheirOwnLanguage(t *testing.T) {
	service, pool, id := readyToApprove(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, "UPDATE users SET language = 'en' WHERE first_name = 'Ece'"); err != nil {
		t.Fatal(err)
	}

	// Ece reads English, and nobody decided what she should get.
	var missing *campaign.MissingTextError
	if _, err := service.Approve(ctx, id, now(good)); !errors.As(err, &missing) || missing.People[english] != 1 {
		t.Fatalf("err = %v, want a MissingTextError for en", err)
	}
	if n := count(t, pool, "SELECT count(*) FROM messages"); n != 0 {
		t.Fatalf("%d messages, want 0", n)
	}

	hello := content.Content{SMS: "Hello {{first_name}}", EmailSubject: "Subject", EmailBody: "Text"}
	if err := service.SaveContent(ctx, id, english, hello); err != nil {
		t.Fatal(err)
	}
	// Both texts were stored, but the person saw only one of them.
	if _, err := service.Approve(ctx, id, now(good)); !errors.Is(err, campaign.ErrContentChanged) {
		t.Errorf("err = %v, want ErrContentChanged", err)
	}
	both := campaign.ApprovalRequest{Texts: []campaign.Text{{Version: english, Content: hello}, {Version: turkish, Content: good}}}
	if _, err := service.Approve(ctx, id, both); err != nil {
		t.Fatal(err)
	}
	if n := count(t, pool, `
		SELECT count(*) FROM messages m JOIN users u ON u.id = m.user_id
		WHERE m.channel = 'email' AND m.subject = CASE u.first_name WHEN 'Ece' THEN 'Subject' ELSE 'Konu' END`); n != 2 {
		t.Errorf("%d emails are in the right language, want 2", n)
	}
}

func TestABTestSplitsPeopleInHalves(t *testing.T) {
	service, pool, id := readyToApprove(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (first_name, last_name, email, phone, city, sms_consent, email_consent)
		SELECT 'Can', 'Ak', n || '@test.example.com', 'p' || n, 'Ankara', true, true FROM generate_series(1, 1000) n`); err != nil {
		t.Fatal(err)
	}
	b := content.Content{SMS: "B {{first_name}}", EmailSubject: "B", EmailBody: "B"}
	versionB := campaign.Version{Language: "tr", Variant: "B"}
	if err := service.SaveContent(ctx, id, versionB, b); err != nil {
		t.Fatal(err)
	}
	request := campaign.ApprovalRequest{Texts: append(texts(good), campaign.Text{Version: versionB, Content: b})}
	if _, err := service.Approve(ctx, id, request); err != nil {
		t.Fatal(err)
	}

	if n := count(t, pool, "SELECT count(DISTINCT user_id) FROM messages WHERE variant = 'B'"); n < 420 || n > 580 {
		t.Errorf("%d of about 1000 people get B, want about half", n)
	}
	if n := count(t, pool, "SELECT count(*) FROM (SELECT FROM messages GROUP BY user_id HAVING count(DISTINCT variant) > 1) p"); n != 0 {
		t.Errorf("%d people get A on one channel and B on the other", n)
	}
	if n := count(t, pool, "SELECT count(*) FROM messages WHERE (variant = 'B') <> (body LIKE 'B%')"); n != 0 {
		t.Errorf("%d messages have the text of the other variant", n)
	}
}

func TestABTestNeedsBothTexts(t *testing.T) {
	service, pool, id := readyToApprove(t)
	ctx := context.Background()
	// Only B exists in English, so an English reader in half A has no text.
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (first_name, last_name, email, phone, city, sms_consent, email_consent, language)
		SELECT 'Eve', 'Ak', n || '@test.example.com', 'p' || n, 'Ankara', true, true, 'en' FROM generate_series(1, 50) n`); err != nil {
		t.Fatal(err)
	}
	all := texts(good)
	for _, version := range []campaign.Version{{Language: "tr", Variant: "B"}, {Language: "en", Variant: "B"}} {
		if err := service.SaveContent(ctx, id, version, good); err != nil {
			t.Fatal(err)
		}
		all = append(all, campaign.Text{Version: version, Content: good})
	}
	var missing *campaign.MissingTextError
	if _, err := service.Approve(ctx, id, campaign.ApprovalRequest{Texts: all}); !errors.As(err, &missing) || len(missing.People) != 1 || missing.People[english] < 10 {
		t.Errorf("err = %v, want a MissingTextError for en A", err)
	}
}
