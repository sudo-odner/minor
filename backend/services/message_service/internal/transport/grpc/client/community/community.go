package community

import (
	"context"

	"github.com/google/uuid"
	"github.com/sudo-odner/minor-shared/pkg/authz"
	communityv1 "github.com/sudo-odner/minor-shared/pkg/pb/community/v1"
	"github.com/sudo-odner/minor/backend/services/message_service/internal/models"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type Client struct {
	client communityv1.CommunityServiceClient
}

func New(client communityv1.CommunityServiceClient) *Client {
	return &Client{
		client: client,
	}
}

func (c *Client) FetchPermission(ctx context.Context, userID, channelID uuid.UUID) (authz.Permission, error) {
	resp, err := c.client.FetchPermission(ctx, &communityv1.FetchPermissionRequest{
		UserId: userID.String(), ChannelId: channelID.String(),
	})
	switch status.Code(err) {
	case codes.NotFound:
		return 0, models.ErrChannelNotFound
	case codes.PermissionDenied:
		return 0, models.ErrPermissionDenied
	case codes.OK:
		return authz.Permission(resp.GetPermissionMask()), nil
	default:
		return 0, err
	}
}
