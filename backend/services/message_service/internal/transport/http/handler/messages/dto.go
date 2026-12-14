package messages

import (
	"github.com/sudo-odner/minor/backend/services/message_service/internal/models"
	"time"
)

type Message struct {
	Attachment *models.Attachment `json:"attachment,omitempty"`
	ChannelID  string             `json:"channel_id"`
	MessageID  string             `json:"message_id"`
	AuthorID   string             `json:"author_id"`
	Content    string             `json:"content"`
	ReplyTo    string             `json:"reply_to"`
	CreateAt   time.Time          `json:"create_at"`
}

type ReqSaveMessage struct {
	AttachmentID string `json:"attachment_id"`
	Content      string `json:"content" validate:"required_without=AttachmentID"`
	ReplyTo      string `json:"reply_to" validate:"omitempty,uuid"`
}

type ResGetMessages struct {
	Messages []Message `json:"messages"`
}
