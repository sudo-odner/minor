package app

import (
	"context"
	"github.com/sudo-odner/minor-shared/pkg/authz"
	communityv1 "github.com/sudo-odner/minor-shared/pkg/pb/community/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"net/http"
	"os"

	"github.com/go-chi/chi"
	httpapp "github.com/sudo-odner/minor/backend/services/gateway_service/internal/app/http"
	"github.com/sudo-odner/minor/backend/services/gateway_service/internal/broker/nats"
	"github.com/sudo-odner/minor/backend/services/gateway_service/internal/client/grpc/auth"
	"github.com/sudo-odner/minor/backend/services/gateway_service/internal/client/grpc/presence"
	"github.com/sudo-odner/minor/backend/services/gateway_service/internal/config"
	gatewayHandler "github.com/sudo-odner/minor/backend/services/gateway_service/internal/server/websocket"
	gatewayService "github.com/sudo-odner/minor/backend/services/gateway_service/internal/service/gateway"
	"go.uber.org/zap"
)

type App struct {
	GatewayHTTPServer *httpapp.GatewayHTTPServer
	log               *zap.Logger
}

func New(log *zap.Logger, cfg *config.Config) *App {
	const op = "app.New"

	log = log.With(
		zap.String("op", op),
	)

	log.Info("starting initialize app")

	hub := gatewayService.NewHub(log)

	natsApp, err := nats.New(log, cfg)
	if err != nil {
		log.Error("failed to initialize nats instance")
		panic(err)
	}

	target := os.Getenv("COMMUNITY_GRPC_ADDR")
	if target == "" {
		target = "community-service:50051"
	}
	communityConn, err := grpc.NewClient(target, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		panic(err)
	}
	community := communityv1.NewCommunityServiceClient(communityConn)
	canView := func(ctx context.Context, userID, channelID string) bool {
		result, err := community.FetchPermission(ctx, &communityv1.FetchPermissionRequest{UserId: userID, ChannelId: channelID})
		return err == nil && authz.Has(authz.Permission(result.GetPermissionMask()), authz.PermViewChannel)
	}
	cm := nats.NewConsumerManager(natsApp.Conn, natsApp.JS, log, hub, canView)

	cm.StartAllConsumers(context.Background())

	authClient, err := auth.New(log, cfg)
	if err != nil {
		log.Error("failed to initialize auth grpc client", zap.Error(err))
		panic(err)
	}

	presenceClient, err := presence.New(log, cfg)
	if err != nil {
		log.Error("failed to initialize auth grpc client", zap.Error(err))
		panic(err)
	}

	handler := gatewayHandler.NewGatewayHandler(log, hub, authClient, presenceClient, natsApp.Conn)

	r := chi.NewRouter()
	r.Get("/gateway", handler.HandleWS)
	r.Get("/health", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })

	httpApp := httpapp.New(log, cfg, r)

	return &App{
		GatewayHTTPServer: httpApp,
		log:               log,
	}
}
