package seed_test

import (
	"context"
	"testing"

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

	var combinations, realAddresses int
	err := pool.QueryRow(ctx, `
		SELECT count(DISTINCT (sms_consent, email_consent)),
		       count(*) FILTER (WHERE email NOT LIKE '%@example.com')
		FROM users`).Scan(&combinations, &realAddresses)
	if err != nil {
		t.Fatal(err)
	}
	if combinations != 4 {
		t.Errorf("got %d consent combinations, want all 4", combinations)
	}
	if realAddresses != 0 {
		t.Errorf("%d users have an address outside example.com", realAddresses)
	}
}
