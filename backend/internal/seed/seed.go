// Package seed fills an empty database with fake users.
package seed

import (
	"context"
	"fmt"
	"math/rand/v2"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// UserCount is the number of users the seed creates.
const UserCount = 5000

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
			[]string{"first_name", "last_name", "email", "phone", "city", "sms_consent", "email_consent"},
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
		rows[i] = []any{first, last, email, phone, city, smsConsent, emailConsent}
	}
	return rows
}
