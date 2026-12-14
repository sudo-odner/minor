package http

import (
	"context"
	"github.com/google/uuid"
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/sudo-odner/minor/backend/services/user_service/internal/server/http/handler"
	"go.uber.org/zap"
)

type Handlers struct {
	User       *handler.UserHandler
	Friend     *handler.FriendHandler
	CanMessage func(context.Context, uuid.UUID, uuid.UUID) (bool, error)
}

func NewRouter(log *zap.Logger, handlers Handlers) http.Handler {
	r := chi.NewRouter()

	r.Use(middleware.RequestID)
	r.Use(middleware.Logger)
	r.Use(middleware.Recoverer)

	r.Get("/internal/direct/{peer}", func(w http.ResponseWriter, r *http.Request) {
		user, userErr := uuid.Parse(r.Header.Get("X-User-ID"))
		peer, peerErr := uuid.Parse(chi.URLParam(r, "peer"))
		if userErr != nil || peerErr != nil || user == peer {
			http.Error(w, "invalid direct conversation", http.StatusBadRequest)
			return
		}
		allowed, err := handlers.CanMessage(r.Context(), user, peer)
		if err != nil {
			http.Error(w, "relationship service unavailable", http.StatusServiceUnavailable)
			return
		}
		if !allowed {
			http.Error(w, "direct conversation forbidden", http.StatusForbidden)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	// API Routes
	r.Route("/api/v1/users", func(r chi.Router) {
		r.Post("/", handlers.User.CreateUser())
		r.Get("/me", handlers.User.GetMe())
		r.Get("/search", handlers.User.SearchUser())
		r.Get("/{user_id}", handlers.User.GetUser())
		r.Patch("/", handlers.User.UpdateUser())
		r.Delete("/", handlers.User.DeleteUser())

		// Friends sub-routes
		r.Route("/friends", func(r chi.Router) {
			r.Get("/", handlers.Friend.FriendList())
			r.Get("/requests", handlers.Friend.FriendRequestList())
			r.Post("/requests/{friend_id}", handlers.Friend.SendFriendRequest())
			r.Patch("/requests/{friend_id}", handlers.Friend.AnswerFriendRequest())
			r.Delete("/{friend_id}", handlers.Friend.DeleteFriendship())
			r.Post("/block/{friend_id}", handlers.Friend.BlockUser())
		})
	})

	return r
}
