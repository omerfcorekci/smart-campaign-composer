// Package seed fills an empty database with fake users and their history.
package seed

import (
	"context"
	"fmt"
	"math/rand/v2"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// UserCount is the number of users the seed creates.
const UserCount = 5000

// historyDays is how far back the cart and purchase history goes.
const historyDays = 180

var (
	firstNames = []string{
		"Ahmet", "Ayşe", "Barış", "Burak", "Can", "Cem", "Ceren", "Çağla", "Deniz", "Derya",
		"Ebru", "Ece", "Elif", "Emre", "Esra", "Fatma", "Furkan", "Gizem", "Gökhan", "Hakan",
		"Hüseyin", "İrem", "Kerem", "Mehmet", "Melis", "Merve", "Murat", "Mustafa", "Özge", "Selin",
		"Serkan", "Şeyma", "Tolga", "Tuğçe", "Umut", "Yasemin", "Yusuf", "Zeynep",
	}
	lastNames = []string{
		"Acar", "Aksoy", "Arslan", "Aydın", "Bulut", "Çelik", "Çetin", "Demir", "Doğan", "Erdoğan",
		"Güneş", "Kaplan", "Kara", "Kaya", "Kılıç", "Koç", "Korkmaz", "Öztürk", "Polat", "Şahin",
		"Şimşek", "Taş", "Turan", "Yalçın", "Yavuz", "Yıldırım", "Yıldız", "Yılmaz",
	}
	// Larger cities appear more often.
	cities = []string{
		"İstanbul", "İstanbul", "İstanbul", "İstanbul", "Ankara", "Ankara", "İzmir", "İzmir",
		"Bursa", "Antalya", "Adana", "Konya", "Gaziantep", "Kayseri", "Eskişehir", "Trabzon",
	}
	toASCII = strings.NewReplacer(
		"ç", "c", "ğ", "g", "ı", "i", "ö", "o", "ş", "s", "ü", "u",
		"Ç", "c", "Ğ", "g", "İ", "i", "Ö", "o", "Ş", "s", "Ü", "u",
	)
)

// Cities returns the names of all cities in the seed, in alphabetical order.
func Cities() []string {
	names := slices.Clone(cities)
	slices.Sort(names)
	return slices.Compact(names)
}

// Users creates the fake users, or does nothing when the table already has
// rows. The generator has a fixed seed, so every clean start gets the same
// people.
func Users(ctx context.Context, pool *pgxpool.Pool) (created int64, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users)").Scan(&exists); err != nil {
			return fmt.Errorf("check existing users: %w", err)
		}
		if exists {
			return nil
		}
		created, err = tx.CopyFrom(ctx,
			pgx.Identifier{"users"},
			[]string{"first_name", "last_name", "email", "phone", "city", "sms_consent", "email_consent", "language"},
			pgx.CopyFromRows(userRows()),
		)
		if err != nil {
			return fmt.Errorf("insert users: %w", err)
		}
		return nil
	})
	return created, err
}

func userRows() [][]any {
	random := rand.New(rand.NewPCG(1, 1))
	languages := rand.New(rand.NewPCG(3, 3))
	rows := make([][]any, UserCount)
	for i := range rows {
		first := firstNames[random.IntN(len(firstNames))]
		last := lastNames[random.IntN(len(lastNames))]
		// example.com is reserved, so these addresses can never be real.
		email := strings.ToLower(toASCII.Replace(first+"."+last)) + fmt.Sprintf(".%d@example.com", i+1)
		phone := fmt.Sprintf("+90500%07d", i+1)
		city := cities[random.IntN(len(cities))]
		smsConsent := random.Float64() < 0.70
		emailConsent := random.Float64() < 0.80
		language := "tr"
		if languages.Float64() < 0.12 {
			language = "en"
		}
		rows[i] = []any{first, last, email, phone, city, smsConsent, emailConsent, language}
	}
	return rows
}

// Events gives the users a cart and purchase history that ends at now, or does
// nothing when the table already has rows.
func Events(ctx context.Context, pool *pgxpool.Pool, now time.Time) (created int64, err error) {
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		var exists bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM user_events)").Scan(&exists); err != nil {
			return fmt.Errorf("check existing events: %w", err)
		}
		if exists {
			return nil
		}
		rows, err := tx.Query(ctx, "SELECT id FROM users ORDER BY id")
		if err != nil {
			return fmt.Errorf("list users: %w", err)
		}
		userIDs, err := pgx.CollectRows(rows, pgx.RowTo[int64])
		if err != nil {
			return fmt.Errorf("list users: %w", err)
		}
		created, err = tx.CopyFrom(ctx,
			pgx.Identifier{"user_events"},
			[]string{"user_id", "type", "amount", "occurred_at"},
			pgx.CopyFromRows(eventRows(userIDs, now)),
		)
		if err != nil {
			return fmt.Errorf("insert events: %w", err)
		}
		return nil
	})
	return created, err
}

// eventRows gives each user up to six cart additions. About half of them end
// in a purchase within two days.
func eventRows(userIDs []int64, now time.Time) [][]any {
	random := rand.New(rand.NewPCG(2, 2))
	var rows [][]any
	for _, userID := range userIDs {
		for range random.IntN(7) {
			addedAt := now.Add(-time.Duration(random.Int64N(int64(historyDays * 24 * time.Hour))))
			rows = append(rows, []any{userID, "cart_add", nil, addedAt})

			boughtAt := addedAt.Add(time.Duration(random.Int64N(int64(48 * time.Hour))))
			if random.IntN(2) == 0 && boughtAt.Before(now) {
				amount := 50 + random.IntN(4950)
				rows = append(rows, []any{userID, "purchase", amount, boughtAt})
			}
		}
	}
	return rows
}
