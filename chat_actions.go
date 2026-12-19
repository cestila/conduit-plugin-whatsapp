package main

import (
	"context"
	"fmt"
	"strings"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// SendChatAction traduce la acción del core a presencia de WhatsApp: escribiendo,
// grabando audio o pausado (cancelar).
func (p *WhatsAppPlugin) SendChatAction(ctx context.Context, req *conduitv1.PluginChatActionRequest) (*conduitv1.PluginChatActionResponse, error) {
	p.mu.RLock()
	client := p.client
	p.mu.RUnlock()
	if client == nil || !client.IsConnected() {
		return nil, status.Error(codes.Unavailable, "el cliente de WhatsApp no está conectado")
	}
	chatJID, ok := resolveRecipientJID(req.GetRemoteChatId())
	if !ok {
		return &conduitv1.PluginChatActionResponse{Success: false, ErrorMessage: fmt.Sprintf("destinatario de WhatsApp inválido: %s", req.GetRemoteChatId())}, nil
	}
	action := strings.ToLower(strings.TrimSpace(req.GetAction()))
	state := types.ChatPresenceComposing
	media := types.ChatPresenceMediaText
	switch action {
	case "typing", "uploading_photo", "uploading_document":
		state = types.ChatPresenceComposing
		media = types.ChatPresenceMediaText
	case "recording_audio":
		state = types.ChatPresenceComposing
		media = types.ChatPresenceMediaAudio
	case "cancel", "paused":
		state = types.ChatPresencePaused
		media = types.ChatPresenceMediaText
	default:
		return &conduitv1.PluginChatActionResponse{Success: false, ErrorMessage: fmt.Sprintf("acción de chat no soportada: %s", action)}, nil
	}
	if err := client.SendChatPresence(ctx, chatJID, state, media); err != nil {
		return &conduitv1.PluginChatActionResponse{Success: false, ErrorMessage: fmt.Sprintf("error enviando acción de chat a WhatsApp: %v", err)}, nil
	}
	return &conduitv1.PluginChatActionResponse{Success: true}, nil
}

// ForwardMessage: WhatsApp no expone reenvío nativo por API; el core cae al
// reenvío local del contenido.
func (p *WhatsAppPlugin) ForwardMessage(ctx context.Context, req *conduitv1.PluginForwardMessageRequest) (*conduitv1.PluginForwardMessageResponse, error) {
	return &conduitv1.PluginForwardMessageResponse{
		Success:      false,
		ErrorMessage: "WhatsApp no soporta reenvío nativo; reenviando contenido",
	}, nil
}
