// Package outbound carries messages the bot starts by itself (budget alerts,
// reminders, reports) from the service that decides to send them to the
// Conversation Service, which streams them to channel adapters.
//
// It uses Redis pub/sub: delivery is at most once and a message is lost when
// no adapter is subscribed. That is acceptable for Phase 2. Phase 3 replaces
// the producer side with NATS JetStream events (RUPI-301), which are durable.
package outbound

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/redis/go-redis/v9"
	"google.golang.org/protobuf/encoding/protojson"

	conversationv1 "github.com/suryasuharna23/rupi/gen/rupi/conversation/v1"
)

const keyPrefix = "outbound:"

// Bus publishes and subscribes to outbound messages per channel.
type Bus struct{ rdb *redis.Client }

func New(rdb *redis.Client) *Bus { return &Bus{rdb: rdb} }

// Publish sends msg to every subscriber of channel.
func (b *Bus) Publish(ctx context.Context, channel string, msg *conversationv1.OutboundMessage) error {
	data, err := protojson.Marshal(msg)
	if err != nil {
		return fmt.Errorf("encode outbound message: %w", err)
	}
	if err := b.rdb.Publish(ctx, keyPrefix+channel, data).Err(); err != nil {
		return fmt.Errorf("publish outbound message: %w", err)
	}
	return nil
}

// Subscribe returns a channel of messages for one channel name. The
// subscription is active when Subscribe returns, so nothing published after it
// is missed. The returned channel closes when ctx ends.
func (b *Bus) Subscribe(ctx context.Context, channel string) (<-chan *conversationv1.OutboundMessage, error) {
	ps := b.rdb.Subscribe(ctx, keyPrefix+channel)
	if _, err := ps.Receive(ctx); err != nil { // waits for the subscription confirmation
		ps.Close()
		return nil, fmt.Errorf("subscribe to outbound messages: %w", err)
	}
	out := make(chan *conversationv1.OutboundMessage, 16)
	go func() {
		defer close(out)
		defer ps.Close()
		in := ps.Channel()
		for {
			select {
			case <-ctx.Done():
				return
			case m, ok := <-in:
				if !ok {
					return
				}
				var msg conversationv1.OutboundMessage
				if err := protojson.Unmarshal([]byte(m.Payload), &msg); err != nil {
					slog.Warn("dropping unreadable outbound message", "err", err)
					continue
				}
				select {
				case out <- &msg:
				case <-ctx.Done():
					return
				}
			}
		}
	}()
	return out, nil
}
