package tracking_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database/dbtest"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/tracking"
)

// newDatabase has an old finished campaign (1), a running one (2), and a draft (3).
func newDatabase(t *testing.T) *pgxpool.Pool {
	t.Helper()
	pool := dbtest.New(t)
	_, err := pool.Exec(context.Background(), `
		INSERT INTO campaigns (brief, rule, approved_at) VALUES
			('Eski',   '{}', now() - interval '1 day'),
			('Yeni',   '{}', now()),
			('Taslak', '{}', NULL);
		INSERT INTO users (first_name, last_name, email, phone, city, sms_consent, email_consent)
		SELECT 'Can', 'Ak', n || '@example.com', n::text, 'Ankara', true, true FROM generate_series(1, 5) n;
		INSERT INTO messages (campaign_id, user_id, channel, recipient, body, status, created_at)
		SELECT v.campaign, v.person, v.channel, 'x', 'x', v.status, now() - interval '90 seconds'
		FROM (VALUES
			(1, 1, 'sms',   'sent'),
			(2, 1, 'sms',   'sent'),
			(2, 2, 'sms',   'sent'),
			(2, 3, 'sms',   'failed'),
			(2, 4, 'sms',   'pending'),
			(2, 5, 'sms',   'sending'),
			(2, 5, 'email', 'canceling'),
			(2, 1, 'email', 'skipped'),
			(2, 2, 'email', 'sent')
		) AS v (campaign, person, channel, status);
		UPDATE messages SET variant = 'B' WHERE campaign_id = 2 AND user_id = 2`)
	if err != nil {
		t.Fatal(err)
	}
	return pool
}

func TestListShowsApprovedCampaignsNewestFirst(t *testing.T) {
	campaigns, err := tracking.NewService(newDatabase(t)).List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(campaigns) != 2 || campaigns[0].Brief != "Yeni" || campaigns[1].Brief != "Eski" {
		t.Fatalf("campaigns = %+v, want Yeni and Eski", campaigns)
	}
	want := tracking.Status{
		SMS:   tracking.Counts{Pending: 2, Sent: 2, Failed: 1},
		Email: tracking.Counts{Sent: 1, Skipped: 1, Checking: 1},
		A:     tracking.Variant{Messages: 6, Sent: 1},
		B:     tracking.Variant{Messages: 2, Sent: 2},
	}
	if campaigns[0].Status != want || campaigns[0].Status.Done() || !campaigns[1].Status.Done() {
		t.Errorf("campaigns = %+v, want %+v for the running one", campaigns, want)
	}
}

func TestStatus(t *testing.T) {
	service := tracking.NewService(newDatabase(t))
	status, err := service.Status(context.Background(), 1)
	if want := (tracking.Status{SMS: tracking.Counts{Sent: 1}, A: tracking.Variant{Messages: 1, Sent: 1}}); err != nil || status != want {
		t.Errorf("status = %+v, err = %v; want %+v", status, err, want)
	}
	for name, id := range map[string]int64{"draft": 3, "unknown": 99} {
		if _, err := service.Status(context.Background(), id); !errors.Is(err, tracking.ErrNotFound) {
			t.Errorf("%s: err = %v, want ErrNotFound", name, err)
		}
	}
}

func TestMetrics(t *testing.T) {
	pool := newDatabase(t)
	if _, err := pool.Exec(context.Background(), "UPDATE channels SET paused_until = now() + interval '1 hour' WHERE name = 'sms'"); err != nil {
		t.Fatal(err)
	}
	metrics, err := tracking.NewService(pool).Metrics(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{
		`campaign_messages{channel="sms",status="sent"} 3`,
		`campaign_messages{channel="sms",status="pending"} 1`,
		`campaign_messages{channel="email",status="failed"} 0`,
		`campaign_oldest_pending_seconds{channel="sms"} 90.`,
		`campaign_oldest_pending_seconds{channel="email"} 0.0`,
		`campaign_channel_paused{channel="sms"} 1`,
		`campaign_channel_paused{channel="email"} 0`,
	} {
		if !strings.Contains(metrics, "\n"+line) {
			t.Errorf("no line %q in\n%s", line, metrics)
		}
	}
}
