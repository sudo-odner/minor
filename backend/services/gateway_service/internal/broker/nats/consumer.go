package nats

import (
	"context"
	"encoding/json"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/sudo-odner/minor/backend/services/gateway_service/internal/service/gateway"
	"go.uber.org/zap"
)

type ConsumerManager struct {
	nc      *nats.Conn
	js      jetstream.JetStream
	log     *zap.Logger
	hub     *gateway.Hub
	canView func(context.Context, string, string) bool
}

func NewConsumerManager(nc *nats.Conn, js jetstream.JetStream, log *zap.Logger, hub *gateway.Hub, canView func(context.Context, string, string) bool) *ConsumerManager {
	return &ConsumerManager{
		nc:      nc,
		js:      js,
		log:     log,
		hub:     hub,
		canView: canView,
	}
}

func (cm *ConsumerManager) StartAllConsumers(ctx context.Context) error {
	const op = "broker.nats.StartAllConsumers"

	log := cm.log.With(
		zap.String("op", op),
	)

	_, err := cm.nc.Subscribe("chat.message.>", func(msg *nats.Msg) {
		var data map[string]any
		if err := json.Unmarshal(msg.Data, &data); err != nil {
			return
		}
		channelID, ok := data["channel_id"].(string)
		if !ok || channelID == "" {
			return
		}
		eventType := "MESSAGE_CREATE"
		if msg.Subject == "chat.message.deleted" {
			eventType = "MESSAGE_DELETE"
		}
		if authorID, ok := data["user_id"]; ok {
			data["author_id"] = authorID
		}
		if createdAt, ok := data["created_at"]; ok {
			data["create_at"] = createdAt
		}
		payload, err := json.Marshal(map[string]any{"op": 1, "t": eventType, "d": data})
		if err == nil {
			if users, ok := data["direct_users"].([]any); ok && len(users) == 2 {
				cm.hub.BroadcastWhere(payload, func(userID string) bool { return users[0] == userID || users[1] == userID })
			} else {
				cm.broadcastChannel(ctx, channelID, payload)
			}
		}
	})
	if err != nil {
		return err
	}

	go func() {
		cons, err := cm.js.CreateOrUpdateConsumer(ctx, "COMMUNITY_STREAM", jetstream.ConsumerConfig{
			Durable:       "gateway_community_worker",
			FilterSubject: "community.>",
		})
		if err != nil {
			log.Warn("failed to initialize community stream", zap.Error(err))
			return
		}

		iter, err := cons.Consume(func(msg jetstream.Msg) {
			subject := msg.Subject()
			var rawData map[string]any
			if err := json.Unmarshal(msg.Data(), &rawData); err == nil {
				var tType string
				switch subject {
				case "community.channel.created":
					tType = "CHANNEL_CREATE"
				case "community.channel.updated":
					tType = "CHANNEL_UPDATE"
				case "community.channel.deleted":
					tType = "CHANNEL_DELETE"
				case "community.member.added":
					tType = "MEMBER_ADD"
				case "community.member.removed":
					tType = "MEMBER_REMOVE"
				}

				if tType != "" {
					wsPayload := map[string]any{
						"op": 1,
						"t":  tType,
						"d":  rawData,
					}
					wrappedBytes, err := json.Marshal(wsPayload)
					if err == nil {
						cm.hub.Broadcast(wrappedBytes)
					}
				}
			}
			msg.Ack()
		})
		if err != nil {
			log.Warn("failed to consume community stream", zap.Error(err))
			return
		}
		<-ctx.Done()
		iter.Stop()
	}()

	cm.nc.Subscribe("presence.status.updated", func(m *nats.Msg) {
		log.Info("received presence status update from NATS", zap.String("data", string(m.Data)))
		var rawData map[string]any
		if err := json.Unmarshal(m.Data, &rawData); err == nil {
			wsPayload := map[string]any{
				"op": 1,
				"t":  "PRESENCE_UPDATE",
				"d":  rawData,
			}
			if wrappedBytes, err := json.Marshal(wsPayload); err == nil {
				cm.hub.Broadcast(wrappedBytes)
			}
		} else {
			cm.hub.Broadcast(m.Data)
		}
	})
	_, err = cm.nc.Subscribe("user.typing.*", func(msg *nats.Msg) {
		var event struct {
			Data struct {
				ChannelID string `json:"channel_id"`
			} `json:"d"`
		}
		if json.Unmarshal(msg.Data, &event) == nil && event.Data.ChannelID != "" {
			cm.broadcastChannel(ctx, event.Data.ChannelID, msg.Data)
		}
	})
	if err != nil {
		return err
	}

	return nil
}

func (cm *ConsumerManager) broadcastChannel(ctx context.Context, channelID string, payload []byte) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cm.hub.BroadcastWhere(payload, func(userID string) bool {
		return cm.canView(ctx, userID, channelID)
	})
}
