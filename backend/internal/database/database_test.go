package database_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/pressly/goose/v3"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database/dbtest"
)

// open returns a migrated database, its address, and a way to change versions.
func open(t *testing.T) (*sql.DB, string, *goose.Provider) {
	t.Helper()
	url := dbtest.New(t).Config().ConnString()
	db, err := sql.Open("pgx", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	migrator, err := database.NewMigrator(db)
	if err != nil {
		t.Fatal(err)
	}
	return db, url, migrator
}

func TestMigrateAgainChangesNothing(t *testing.T) {
	_, url, _ := open(t)
	if err := database.Migrate(context.Background(), url); err != nil {
		t.Error(err)
	}
}

func TestMigrationsCanBeTakenBack(t *testing.T) {
	ctx := context.Background()
	db, _, migrator := open(t)
	if _, err := migrator.DownTo(ctx, 0); err != nil {
		t.Fatalf("down: %v", err)
	}
	var tables int
	err := db.QueryRowContext(ctx, `
		SELECT count(*) FROM information_schema.tables
		WHERE table_schema = 'public' AND table_name NOT LIKE 'river_%' AND table_name <> 'goose_db_version'`).Scan(&tables)
	if err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Errorf("%d of our tables are left", tables)
	}
	if _, err := migrator.Up(ctx); err != nil {
		t.Errorf("up again: %v", err)
	}
}

// Version 5 kept one list of conditions and one text on the campaign itself.
func TestOldCampaignsSurviveTheMigrations(t *testing.T) {
	ctx := context.Background()
	db, _, migrator := open(t)
	if _, err := migrator.DownTo(ctx, 5); err != nil {
		t.Fatal(err)
	}
	if _, err := db.ExecContext(ctx, `
		INSERT INTO users (first_name, last_name, email, phone, city, sms_consent, email_consent)
		VALUES ('Can', 'Ak', 'can@example.com', '1', 'Ankara', true, true);
		INSERT INTO campaigns (brief, rule, sms, email_subject, email_body)
		VALUES ('brief', '{"conditions":[{"type":"all_users"}],"unsupported":["x"]}', 'Merhaba', 'Konu', 'Metin');
		INSERT INTO messages (campaign_id, user_id, channel, recipient, body, attempts)
		VALUES (1, 1, 'sms', '1', 'Merhaba', 0), (1, 1, 'email', 'can@example.com', 'Metin', 2)`); err != nil {
		t.Fatal(err)
	}
	if _, err := migrator.Up(ctx); err != nil {
		t.Fatal(err)
	}

	tests := map[string]struct{ query, want string }{
		"the rule has one group":             {"SELECT rule::text FROM campaigns", `{"any_of": [{"all_of": [{"type": "all_users"}]}], "unsupported": ["x"]}`},
		"the text is Turkish and version A":  {"SELECT language || ' ' || variant || ' ' || sms || ' ' || email_subject || ' ' || email_body FROM campaign_texts", "tr A Merhaba Konu Metin"},
		"an untouched message is pending":    {"SELECT status FROM messages WHERE channel = 'sms'", "pending"},
		"a tried message may be on its way":  {"SELECT status FROM messages WHERE channel = 'email'", "sending"},
		"a user reads Turkish until we know": {"SELECT language FROM users", "tr"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			var got string
			if err := db.QueryRowContext(ctx, tt.query).Scan(&got); err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}
