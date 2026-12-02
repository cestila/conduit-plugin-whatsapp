package main

import (
	"context"
	"strings"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// jidCanonicalizer traduce un JID @lid a su número canónico cuando el proveedor lo conoce.
type jidCanonicalizer func(types.JID) types.JID

// GetGroupInfo devuelve la foto del grupo que consume el panel de información del core:
// título, tema, avatar, miembros con su rol y el rol propio. El core la persiste como
// snapshot y la sirve también sin conexión, así que el error sólo se devuelve cuando no
// hay nada que leer.
func (p *WhatsAppPlugin) GetGroupInfo(ctx context.Context, req *conduitv1.PluginGetGroupInfoRequest) (*conduitv1.PluginGroupInfoResponse, error) {
	p.mu.RLock()
	client := p.client
	p.mu.RUnlock()

	if client == nil {
		return nil, status.Error(codes.FailedPrecondition, "whatsapp no está conectado")
	}

	chatID := strings.TrimSpace(req.GetChatId())
	if chatID == "" {
		return nil, status.Error(codes.InvalidArgument, "chat_id es obligatorio")
	}
	jid, err := types.ParseJID(chatID)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "chat_id inválido %q: %v", chatID, err)
	}
	if jid.Server != types.GroupServer {
		return nil, status.Errorf(codes.InvalidArgument, "chat_id %q no es un grupo", chatID)
	}

	info, err := client.GetGroupInfo(ctx, jid)
	if err != nil {
		return nil, status.Errorf(codes.Unavailable, "no se pudo leer el grupo: %v", err)
	}

	return p.groupInfoSnapshot(ctx, jid, info), nil
}

// groupInfoSnapshot arma el snapshot que comparten GetGroupInfo y GroupAdmin a partir
// de la respuesta de whatsmeow, con el mismo mapeo de roles y remote_id.
func (p *WhatsAppPlugin) groupInfoSnapshot(ctx context.Context, groupJID types.JID, info *types.GroupInfo) *conduitv1.PluginGroupInfoResponse {
	// p.client se reemplaza al conectar/desconectar: se lee una vez bajo el lock para no
	// mezclar dos clientes en el mismo snapshot.
	p.mu.RLock()
	client := p.client
	p.mu.RUnlock()

	selfJID := types.JID{}
	if client != nil && client.Store != nil && client.Store.ID != nil {
		selfJID = client.Store.ID.ToNonAD()
	}

	return buildGroupInfoResponse(info, selfJID, p.resolveAvatarURL(ctx, groupJID), p.resolveCanonicalJIDForGroup)
}

// resolveCanonicalJIDForGroup adapta resolveCanonicalJID (que necesita contexto) a un
// canonicalizador simple para el mapeo.
func (p *WhatsAppPlugin) resolveCanonicalJIDForGroup(jid types.JID) types.JID {
	return p.resolveCanonicalJID(context.Background(), jid)
}

// buildGroupInfoResponse traduce la respuesta de whatsmeow al contrato del core. Usa la
// misma convención de remote_id que SyncContacts (JID canónico completo) para que el core
// pueda vincular cada miembro con el canal 1:1 ya guardado.
func buildGroupInfoResponse(info *types.GroupInfo, selfJID types.JID, avatarURL string, canonical jidCanonicalizer) *conduitv1.PluginGroupInfoResponse {
	if info == nil {
		return &conduitv1.PluginGroupInfoResponse{SelfRole: "unknown"}
	}

	selfRole := "unknown"
	participants := make([]*conduitv1.PluginGroupParticipant, 0, len(info.Participants))
	for _, participant := range info.Participants {
		target := participant.JID
		// Un participante anónimo (@lid) se reporta con su número cuando el proveedor lo expone.
		if participant.PhoneNumber.User != "" {
			target = participant.PhoneNumber
		}
		target = canonical(target)
		if target.User == "" {
			continue
		}

		role := groupRole(participant.IsSuperAdmin, participant.IsAdmin)
		isSelf := isSelfParticipant(participant, target, selfJID)
		if isSelf {
			selfRole = role
		}

		participants = append(participants, &conduitv1.PluginGroupParticipant{
			RemoteId:    target.String(),
			DisplayName: participant.DisplayName,
			Phone:       phoneFromCanonicalJID(target),
			Role:        role,
			IsSelf:      isSelf,
			Handle:      target.User,
		})
	}

	return &conduitv1.PluginGroupInfoResponse{
		Title:        info.Name,
		Description:  info.Topic,
		AvatarUrl:    avatarURL,
		Participants: participants,
		MemberCount:  int32(len(participants)),
		SelfRole:     selfRole,
	}
}

// groupRole traduce los flags de whatsmeow al rol del panel.
func groupRole(isSuperAdmin, isAdmin bool) string {
	switch {
	case isSuperAdmin:
		return "owner"
	case isAdmin:
		return "admin"
	default:
		return "member"
	}
}

// isSelfParticipant compara la cuenta propia contra el JID reportado y su LID, porque un
// participante puede venir identificado por cualquiera de los dos.
func isSelfParticipant(participant types.GroupParticipant, canonical, selfJID types.JID) bool {
	if selfJID.User == "" {
		return false
	}
	for _, candidate := range []types.JID{participant.JID, participant.LID, canonical, participant.PhoneNumber} {
		if candidate.User != "" && candidate.User == selfJID.User {
			return true
		}
	}
	return false
}
