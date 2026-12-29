package tracking

import (
	"context"
	"fmt"
	"strings"
)

// Metrics returns the state of the delivery in the Prometheus text format.
//
// Everything comes from the database. Counters inside the processes would start
// again at zero with every restart, and each worker would know only its part.
func (s *Service) Metrics(ctx context.Context) (string, error) {
	var out strings.Builder

	fmt.Fprint(&out, "# HELP campaign_messages Messages of approved campaigns by channel and status.\n# TYPE campaign_messages gauge\n")
	rows, err := s.db.Query(ctx, `
		SELECT c.name, s.status, count(m.id)
		FROM channels c
		CROSS JOIN unnest(ARRAY['pending', 'sending', 'sent', 'failed', 'skipped', 'canceling', 'canceled']) AS s (status)
		LEFT JOIN messages m ON m.channel = c.name AND m.status = s.status
		GROUP BY c.name, s.status ORDER BY c.name, s.status`)
	if err != nil {
		return "", fmt.Errorf("count messages: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var channel, status string
		var count int
		if err := rows.Scan(&channel, &status, &count); err != nil {
			return "", fmt.Errorf("count messages: %w", err)
		}
		fmt.Fprintf(&out, "campaign_messages{channel=%q,status=%q} %d\n", channel, status, count)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("count messages: %w", err)
	}

	var waiting, paused strings.Builder
	rows, err = s.db.Query(ctx, `
		SELECT c.name,
		       -- A scheduled message is only waiting once its time has come.
		       greatest(coalesce(extract(epoch FROM now() - min(greatest(m.created_at, p.send_at))), 0), 0)::float8,
		       (c.paused_until > now())::int
		FROM channels c
		LEFT JOIN messages m ON m.channel = c.name AND m.status IN ('pending', 'sending')
		LEFT JOIN campaigns p ON p.id = m.campaign_id
		GROUP BY c.name ORDER BY c.name`)
	if err != nil {
		return "", fmt.Errorf("read channels: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var channel string
		var seconds float64
		var isPaused int
		if err := rows.Scan(&channel, &seconds, &isPaused); err != nil {
			return "", fmt.Errorf("read channels: %w", err)
		}
		fmt.Fprintf(&waiting, "campaign_oldest_pending_seconds{channel=%q} %.1f\n", channel, seconds)
		fmt.Fprintf(&paused, "campaign_channel_paused{channel=%q} %d\n", channel, isPaused)
	}
	if err := rows.Err(); err != nil {
		return "", fmt.Errorf("read channels: %w", err)
	}
	fmt.Fprint(&out, "# HELP campaign_oldest_pending_seconds How long the oldest message is overdue.\n# TYPE campaign_oldest_pending_seconds gauge\n", waiting.String())
	fmt.Fprint(&out, "# HELP campaign_channel_paused Whether the provider's Retry-After pauses the channel.\n# TYPE campaign_channel_paused gauge\n", paused.String())
	return out.String(), nil
}
