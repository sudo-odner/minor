import { api } from './axios';

export interface Attachment {
  id: string;
  name: string;
  size: number;
  url: string;
}

export interface Message {
  attachment?: Attachment;
  message_id: string; // В Go: MessageID
  channel_id: string; // В Go: ChannelID
  author_id: string;  // В Go: AuthorID
  content: string;
  create_at: string;  // ИСПРАВЛЕНО: убрали 'd', теперь совпадает с Go
  username?: string;  // Это поле мы добавим на бэкенде
}

// Загрузка истории (курсорная пагинация)
// src/api/messages.ts

const messagePath = (id: string, direct: boolean) => direct ? `/messages/direct/${id}/` : `/messages/${id}/`;

export async function getMessages(channelId: string, beforeId?: string, direct = false): Promise<Message[]> {
  const response = await api.get(messagePath(channelId, direct), { params: { before_id: beforeId, limit: 50 } });
  return response.data.messages || [];
}

export async function sendMessage(channelId: string, content: string, attachmentId?: string, direct = false): Promise<Message> {
  const response = await api.post(messagePath(channelId, direct), { content, attachment_id: attachmentId });
  return response.data;
}

export async function uploadAttachment(channelId: string, file: File): Promise<Attachment> {
  const data = new FormData();
  data.append("file", file);
  const response = await api.post<Attachment>(`/uploads/channels/${channelId}`, data, {
    headers: { "Content-Type": undefined },
  });
  return response.data;
}

export async function downloadAttachment(attachment: Attachment) {
  const { data } = await api.get<Blob>(attachment.url.replace(/^\/api\/v1/, ""), { responseType: "blob" });
  const url = URL.createObjectURL(data);
  const link = document.createElement("a");
  link.href = url;
  link.download = attachment.name;
  link.click();
  window.setTimeout(() => URL.revokeObjectURL(url), 1000);
}
