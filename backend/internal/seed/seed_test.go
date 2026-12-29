package seed_test

import (
	"context"
	"testing"
	"time"

	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/database/dbtest"
	"github.com/omerfcorekci/smart-campaign-composer/backend/internal/seed"
)

func TestUsersRunsOnce(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)

	first, err := seed.Users(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	second, err := seed.Users(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	if first != seed.UserCount || second != 0 {
		t.Errorf("created %d then %d users, want %d then 0", first, second, seed.UserCount)
	}
}

func TestUsersCoverEveryConsentCombination(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	if _, err := seed.Users(ctx, pool); err != nil {
		t.Fatal(err)
	}

	var combinations, languages, realAddresses int
	err := pool.QueryRow(ctx, `
		SELECT count(DISTINCT (sms_consent, email_consent)), count(DISTINCT language),
		       count(*) FILTER (WHERE email NOT LIKE '%@example.com')
		FROM users`).Scan(&combinations, &languages, &realAddresses)
	if err != nil {
		t.Fatal(err)
	}
	if combinations != 4 {
		t.Errorf("got %d consent combinations, want all 4", combinations)
	}
	if languages != 2 {
		t.Errorf("got %d languages, want 2", languages)
	}
	if realAddresses != 0 {
		t.Errorf("%d users have an address outside example.com", realAddresses)
	}
}

func TestEventsRunOnceAndEndNow(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.New(t)
	if _, err := seed.Users(ctx, pool); err != nil {
		t.Fatal(err)
	}

	now := time.Now()
	first, err := seed.Events(ctx, pool, now)
	if err != nil {
		t.Fatal(err)
	}
	second, err := seed.Events(ctx, pool, now)
	if err != nil {
		t.Fatal(err)
	}
	if first == 0 || second != 0 {
		t.Errorf("created %d then %d events, want some then 0", first, second)
	}

	var future, recentCarts, recentPurchases int
	err = pool.QueryRow(ctx, `
		SELECT count(*) FILTER (WHERE occurred_at > $1),
		       count(*) FILTER (WHERE type = 'cart_add' AND occurred_at > $1 - interval '30 days'),
		       count(*) FILTER (WHERE type = 'purchase' AND occurred_at > $1 - interval '30 days')
		FROM user_events`, now).Scan(&future, &recentCarts, &recentPurchases)
	if err != nil {
		t.Fatal(err)
	}
	if future != 0 || recentCarts == 0 || recentPurchases == 0 {
		t.Errorf("future=%d, recent carts=%d, recent purchases=%d; want 0, some, some", future, recentCarts, recentPurchases)
	}
}
