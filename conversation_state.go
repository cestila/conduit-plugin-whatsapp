package main

import (
	"context"
	"fmt"
	"time"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// buildConversationStatePatches traduce el estado de conversación pedido a los
// patches de app state de WhatsApp (archivar, silenciar, fijar, marcar leído).
func buildConversationStatePatches(chatJID types.JID, req *conduitv1.PluginConversationStateRequest) []appstate.PatchInfo {
	patches := make([]appstate.PatchInfo, 0, 4)
	if req.GetSetArchived() {
		patches = append(patches, appstate.BuildArchive(chatJID, req.GetArchived(), time.Time{}, nil))
	}
	if req.GetSetMuted() {
		muted := req.GetMutedUntilUnix()
		if muted == 0 {
			patches = append(patches, appstate.BuildMuteAbs(chatJID, false, nil))
		} else if muted < 0 {
			patches = append(patches, appstate.BuildMuteAbs(chatJID, true, nil))
		} else {
			// El core guarda muted_until en segundos; WhatsApp usa milisegundos.
			end := muted * 1000
			patches = append(patches, appstate.BuildMuteAbs(chatJID, true, &end))
		}
	}
	if req.GetSetPinned() {
		patches = append(patches, appstate.BuildPin(chatJID, req.GetPinned()))
	}
	if req.GetSetUnreadMarked() {
		patches = append(patches, appstate.BuildMarkChatAsRead(chatJID, !req.GetUnreadMarked(), time.Now(), nil))
	}
	return patches
}

// UpdateConversationState aplica archivado, silencio, fijado y no leído mediante
// app state de WhatsApp. El temporizador de desaparición no tiene builder en
// whatsmeow y se informa como no soportado (el core conserva el valor local).
func (p *WhatsAppPlugin) UpdateConversationState(ctx context.Context, req *conduitv1.PluginConversationStateRequest) (*conduitv1.PluginConversationStateResponse, error) {
	p.mu.RLock()
	client := p.client
	p.mu.RUnlock()
	if client == nil || !client.IsConnected() {
		return nil, status.Error(codes.Unavailable, "el cliente de WhatsApp no está conectado")
	}
	chatJID, ok := resolveRecipientJID(req.GetRemoteChatId())
	if !ok {
		return &conduitv1.PluginConversationStateResponse{Success: false, ErrorMessage: fmt.Sprintf("chat de WhatsApp inválido: %s", req.GetRemoteChatId())}, nil
	}
	patches := buildConversationStatePatches(chatJID, req)
	for _, patch := range patches {
		if err := client.SendAppState(ctx, patch); err != nil {
			return &conduitv1.PluginConversationStateResponse{
				Success:      false,
				ErrorMessage: fmt.Sprintf("error enviando estado a WhatsApp: %v", err),
			}, nil
		}
	}
	resp := &conduitv1.PluginConversationStateResponse{Success: true}
	if req.GetSetDisappearingTtl() {
		resp.ErrorMessage = "el temporizador de desaparición no está soportado por WhatsApp en este plugin"
	}
	return resp, nil
}

// DeleteConversation elimina el chat en WhatsApp mediante app state.
// "Vaciar" (ClearOnly) se rechaza explícitamente porque whatsmeow no expone
// un borrado parcial distinto y usar BuildDeleteChat eliminaría el chat entero.
func (p *WhatsAppPlugin) DeleteConversation(ctx context.Context, req *conduitv1.PluginDeleteConversationRequest) (*conduitv1.PluginDeleteConversationResponse, error) {
	if req.GetClearOnly() {
		return &conduitv1.PluginDeleteConversationResponse{
			Success:      false,
			ErrorMessage: "vaciar chat sin eliminarlo no está soportado por WhatsApp/whatsmeow",
		}, nil
	}
	p.mu.RLock()
	client := p.client
	p.mu.RUnlock()
	if client == nil || !client.IsConnected() {
		return nil, status.Error(codes.Unavailable, "el cliente de WhatsApp no está conectado")
	}
	chatJID, ok := resolveRecipientJID(req.GetRemoteChatId())
	if !ok {
		return &conduitv1.PluginDeleteConversationResponse{Success: false, ErrorMessage: fmt.Sprintf("chat de WhatsApp inválido: %s", req.GetRemoteChatId())}, nil
	}
	patch := appstate.BuildDeleteChat(chatJID, time.Now(), nil, true)
	if err := client.SendAppState(ctx, patch); err != nil {
		return &conduitv1.PluginDeleteConversationResponse{
			Success:      false,
			ErrorMessage: fmt.Sprintf("error eliminando el chat en WhatsApp: %v", err),
		}, nil
	}
	return &conduitv1.PluginDeleteConversationResponse{Success: true}, nil
}
