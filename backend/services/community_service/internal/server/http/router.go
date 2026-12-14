package http

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/google/uuid"
	"github.com/sudo-odner/minor-shared/pkg/authz"
	"github.com/sudo-odner/minor/backend/services/community_service/internal/models"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/sudo-odner/minor/backend/services/community_service/internal/server/http/handler"
	"github.com/sudo-odner/minor/backend/services/community_service/internal/server/middleware/cors"
	"go.uber.org/zap"
)

type Handlers struct {
	Server      handler.ServerHandler
	Channel     handler.ChannelHandler
	Member      handler.MemberHandler
	Role        handler.RoleHandler
	FileAccess  func(context.Context, uuid.UUID, uuid.UUID) (authz.Permission, error)
	VoiceAccess func(context.Context, uuid.UUID, uuid.UUID) (bool, error)
}

func NewRouter(log *zap.Logger, handlers Handlers) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(cors.NewCORS)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	if handlers.FileAccess != nil {
		r.Get("/internal/files/{channel_id}/{action}", func(w http.ResponseWriter, r *http.Request) {
			userID, userErr := uuid.Parse(r.Header.Get("X-User-ID"))
			channelID, channelErr := uuid.Parse(chi.URLParam(r, "channel_id"))
			if userErr != nil || channelErr != nil {
				http.Error(w, "invalid identifier", http.StatusBadRequest)
				return
			}
			required := authz.PermViewChannel
			switch chi.URLParam(r, "action") {
			case "read":
			case "attach":
				required |= authz.PermSendMessages | authz.PermAttachFiles
			default:
				http.NotFound(w, r)
				return
			}
			mask, err := handlers.FileAccess(r.Context(), userID, channelID)
			switch {
			case errors.Is(err, models.ErrNotFound):
				http.NotFound(w, r)
			case errors.Is(err, models.ErrPermissionDenied):
				http.Error(w, "channel access denied", http.StatusForbidden)
			case err != nil:
				http.Error(w, "channel access unavailable", http.StatusServiceUnavailable)
			case !authz.Has(mask, required):
				http.Error(w, "channel access denied", http.StatusForbidden)
			default:
				w.WriteHeader(http.StatusNoContent)
			}
		})
	}
	if handlers.VoiceAccess != nil {
		r.Get("/internal/voice/{channel_id}", func(w http.ResponseWriter, r *http.Request) {
			userID, userErr := uuid.Parse(r.Header.Get("X-User-ID"))
			channelID, channelErr := uuid.Parse(chi.URLParam(r, "channel_id"))
			if userErr != nil || channelErr != nil {
				http.Error(w, "invalid identifier", http.StatusBadRequest)
				return
			}
			canSpeak, err := handlers.VoiceAccess(r.Context(), userID, channelID)
			switch {
			case errors.Is(err, models.ErrNotFound):
				http.NotFound(w, r)
			case errors.Is(err, models.ErrPermissionDenied):
				http.Error(w, "voice access denied", http.StatusForbidden)
			case err != nil:
				log.Error("voice access check failed", zap.Error(err))
				http.Error(w, "voice access check failed", http.StatusServiceUnavailable)
			default:
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]bool{"can_speak": canSpeak})
			}
		})
	}

	// API Routes
	r.Route("/api/v1", func(r chi.Router) {
		// Server endpoints
		r.Route("/servers", func(r chi.Router) {
			r.Get("/@me", handlers.Server.GetUserServers())

			r.Post("/", handlers.Server.CreateServer())

			r.Route("/{server_id}", func(r chi.Router) {
				r.Get("/", handlers.Server.GetServer())
				r.Patch("/", handlers.Server.UpdateServer())
				r.Delete("/", handlers.Server.DeleteServer())

				// Channels nested in Server
				r.Route("/channels", func(r chi.Router) {
					r.Post("/", handlers.Channel.CreateChannel())
					r.Get("/", handlers.Channel.GetServerChannels())
					r.Route("/{channel_id}", func(r chi.Router) {
						r.Patch("/", handlers.Channel.UpdateChannel())
						r.Delete("/", handlers.Channel.DeleteChannel())
						r.Post("/move", handlers.Channel.MoveChannel())
					})
				})

				// Members nested in Server
				r.Route("/members", func(r chi.Router) {
					r.Post("/", handlers.Member.AddMember())
					r.Get("/", handlers.Member.GetServerMembers())
					r.Route("/{user_id}", func(r chi.Router) {
						r.Get("/", handlers.Member.GetServerMember())
						r.Delete("/", handlers.Member.RemoveMember())
						r.Patch("/nickname", handlers.Member.UpdateNickname())
						r.Route("/roles/{role_id}", func(r chi.Router) {
							r.Patch("/", handlers.Member.AddRoleToMember())
							r.Delete("/", handlers.Member.RemoveRoleFromMember())
						})
					})
				})

				// Roles nested in Server
				r.Route("/roles", func(r chi.Router) {
					r.Post("/", handlers.Role.CreateRole())
					r.Get("/", handlers.Role.GetServerRoles())
					r.Route("/{role_id}", func(r chi.Router) {
						r.Patch("/", handlers.Role.UpdateRole())
						r.Delete("/", handlers.Role.DeleteRole())
					})
				})

				// Channel permission overrides nested in Server
				r.Put("/channels/{channel_id}/overrides", handlers.Role.ReplaceChannelPermissionOverrides())
			})
		})
	})

	return r
}
