package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"go.mau.fi/whatsmeow/types/events"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func (p *WhatsAppPlugin) connectedWhatsAppClient() (*whatsmeow.Client, error) {
	p.mu.RLock()
	client := p.client
	p.mu.RUnlock()
	if client == nil {
		return nil, status.Error(codes.FailedPrecondition, "el plugin de WhatsApp no está conectado")
	}
	return client, nil
}

func parseWhatsAppJID(raw string) (types.JID, error) {
	raw = strings.TrimSpace(raw)
	jid, err := types.ParseJID(raw)
	if err != nil {
		// Remote ids pueden venir sólo con dígitos.
		jid, err = types.ParseJID(raw + "@s.whatsapp.net")
	}
	if err != nil {
		return types.JID{}, fmt.Errorf("JID inválido %q: %w", raw, err)
	}
	return jid, nil
}

// CreateGroup crea un grupo de WhatsApp con los participantes pedidos.
func (p *WhatsAppPlugin) CreateGroup(ctx context.Context, req *conduitv1.PluginCreateGroupRequest) (*conduitv1.PluginCreateGroupResponse, error) {
	client, err := p.connectedWhatsAppClient()
	if err != nil {
		return nil, err
	}
	title := strings.TrimSpace(req.GetTitle())
	if title == "" {
		return nil, status.Error(codes.InvalidArgument, "title es obligatorio")
	}
	var participants []types.JID
	for _, raw := range req.GetParticipantRemoteIds() {
		jid, parseErr := parseWhatsAppJID(raw)
		if parseErr != nil {
			return &conduitv1.PluginCreateGroupResponse{Success: false, ErrorMessage: parseErr.Error()}, nil
		}
		participants = append(participants, jid)
	}
	if len(participants) == 0 {
		return &conduitv1.PluginCreateGroupResponse{Success: false, ErrorMessage: "un grupo necesita al menos un participante"}, nil
	}
	info, err := client.CreateGroup(ctx, whatsmeow.ReqCreateGroup{Name: title, Participants: participants})
	if err != nil {
		return &conduitv1.PluginCreateGroupResponse{Success: false, ErrorMessage: fmt.Sprintf("error creando el grupo: %v", err)}, nil
	}
	if desc := strings.TrimSpace(req.GetDescription()); desc != "" {
		_ = client.SetGroupTopic(ctx, info.JID, "", "", desc)
	}
	p.emitWhatsAppGroupUpdated(ctx, client, info.JID)
	return &conduitv1.PluginCreateGroupResponse{Success: true, RemoteChatId: info.JID.String(), Title: title}, nil
}

// UpdateGroupInfo edita nombre y descripción del grupo.
func (p *WhatsAppPlugin) UpdateGroupInfo(ctx context.Context, req *conduitv1.PluginUpdateGroupInfoRequest) (*conduitv1.PluginUpdateGroupInfoResponse, error) {
	client, err := p.connectedWhatsAppClient()
	if err != nil {
		return nil, err
	}
	jid, err := parseWhatsAppJID(req.GetRemoteChatId())
	if err != nil {
		return &conduitv1.PluginUpdateGroupInfoResponse{Success: false, ErrorMessage: err.Error()}, nil
	}
	if strings.TrimSpace(req.GetAvatarPath()) != "" && !req.GetSetTitle() && !req.GetSetDescription() {
		return &conduitv1.PluginUpdateGroupInfoResponse{Success: false, ErrorMessage: "WhatsApp no admite cambiar el avatar desde este cliente"}, nil
	}
	if req.GetSetTitle() {
		if err := client.SetGroupName(ctx, jid, strings.TrimSpace(req.GetTitle())); err != nil {
			return &conduitv1.PluginUpdateGroupInfoResponse{Success: false, ErrorMessage: fmt.Sprintf("error cambiando el nombre: %v", err)}, nil
		}
	}
	if req.GetSetDescription() {
		if err := client.SetGroupTopic(ctx, jid, "", "", strings.TrimSpace(req.GetDescription())); err != nil {
			return &conduitv1.PluginUpdateGroupInfoResponse{Success: false, ErrorMessage: fmt.Sprintf("error cambiando la descripción: %v", err)}, nil
		}
	}
	p.emitWhatsAppGroupUpdated(ctx, client, jid)
	return &conduitv1.PluginUpdateGroupInfoResponse{Success: true}, nil
}

// ManageInviteLink obtiene, revoca o canjea un enlace de invitación.
func (p *WhatsAppPlugin) ManageInviteLink(ctx context.Context, req *conduitv1.PluginManageInviteLinkRequest) (*conduitv1.PluginManageInviteLinkResponse, error) {
	client, err := p.connectedWhatsAppClient()
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(strings.TrimSpace(req.GetAction())) {
	case "join":
		code := whatsAppInviteCode(req.GetLink())
		if code == "" {
			return &conduitv1.PluginManageInviteLinkResponse{Success: false, ErrorMessage: "enlace de invitación inválido"}, nil
		}
		jid, err := client.JoinGroupWithLink(ctx, code)
		if err != nil {
			return &conduitv1.PluginManageInviteLinkResponse{Success: false, ErrorMessage: fmt.Sprintf("error uniéndose al grupo: %v", err)}, nil
		}
		return &conduitv1.PluginManageInviteLinkResponse{Success: true, Link: jid.String()}, nil
	case "get", "revoke":
		jid, err := parseWhatsAppJID(req.GetRemoteChatId())
		if err != nil {
			return &conduitv1.PluginManageInviteLinkResponse{Success: false, ErrorMessage: err.Error()}, nil
		}
		link, err := client.GetGroupInviteLink(ctx, jid, strings.EqualFold(req.GetAction(), "revoke"))
		if err != nil {
			return &conduitv1.PluginManageInviteLinkResponse{Success: false, ErrorMessage: fmt.Sprintf("error gestionando el enlace: %v", err)}, nil
		}
		return &conduitv1.PluginManageInviteLinkResponse{Success: true, Link: link}, nil
	default:
		return nil, status.Error(codes.InvalidArgument, `action debe ser "get", "revoke" o "join"`)
	}
}

// emitWhatsAppGroupUpdated publica el snapshot del grupo tras una mutación confirmada.
func (p *WhatsAppPlugin) emitWhatsAppGroupUpdated(ctx context.Context, client *whatsmeow.Client, jid types.JID) {
	info, err := client.GetGroupInfo(ctx, jid)
	if err != nil || info == nil {
		return
	}
	snapshot := &conduitv1.PluginGroupInfoResponse{
		Title:       info.Name,
		Description: info.Topic,
		MemberCount: int32(len(info.Participants)),
	}
	selfRole := "unknown"
	for _, part := range info.Participants {
		role := "member"
		if part.IsAdmin {
			role = "admin"
		}
		if part.IsSuperAdmin {
			role = "owner"
		}
		isSelf := client.Store != nil && client.Store.ID != nil && part.JID.String() == client.Store.ID.String()
		if isSelf {
			selfRole = role
		}
		snapshot.Participants = append(snapshot.Participants, &conduitv1.PluginGroupParticipant{
			RemoteId:    part.JID.String(),
			DisplayName: part.DisplayName,
			Role:        role,
			IsSelf:      isSelf,
		})
	}
	snapshot.SelfRole = selfRole
	select {
	case p.eventCh <- &conduitv1.PluginEvent{
		EventType:       "group.updated",
		RemoteMessageId: "group-" + jid.String(),
		ChatJid:         jid.String(),
		Body:            info.Name,
		SentAtUnix:      time.Now().Unix(),
		GroupSnapshot:   snapshot,
	}:
	default:
	}
}

func whatsAppInviteCode(link string) string {
	link = strings.TrimSpace(link)
	if idx := strings.LastIndex(link, "/"); idx >= 0 {
		link = link[idx+1:]
	}
	if cut := strings.IndexAny(link, "?&"); cut >= 0 {
		link = link[:cut]
	}
	return strings.TrimSpace(link)
}

// ManageGroupMember aplica ban/unban sobre un participante; WhatsApp no permite
// silenciar a un miembro individual.
func (p *WhatsAppPlugin) ManageGroupMember(ctx context.Context, req *conduitv1.PluginManageGroupMemberRequest) (*conduitv1.PluginManageGroupMemberResponse, error) {
	client, err := p.connectedWhatsAppClient()
	if err != nil {
		return nil, err
	}
	action := strings.ToLower(strings.TrimSpace(req.GetAction()))
	if action == "mute" || action == "unmute" {
		return &conduitv1.PluginManageGroupMemberResponse{Success: false, ErrorMessage: "WhatsApp no permite silenciar a un miembro individual del grupo"}, nil
	}
	var change whatsmeow.ParticipantChange
	switch action {
	case "ban":
		change = whatsmeow.ParticipantChangeRemove
	case "unban":
		change = whatsmeow.ParticipantChangeAdd
	default:
		return nil, status.Error(codes.InvalidArgument, `action debe ser "ban", "unban", "mute" o "unmute"`)
	}
	groupJID, err := parseWhatsAppJID(req.GetRemoteChatId())
	if err != nil {
		return &conduitv1.PluginManageGroupMemberResponse{Success: false, ErrorMessage: err.Error()}, nil
	}
	target, err := parseWhatsAppJID(req.GetRemoteId())
	if err != nil {
		return &conduitv1.PluginManageGroupMemberResponse{Success: false, ErrorMessage: err.Error()}, nil
	}
	if _, err := client.UpdateGroupParticipants(ctx, groupJID, []types.JID{target}, change); err != nil {
		return &conduitv1.PluginManageGroupMemberResponse{Success: false, ErrorMessage: fmt.Sprintf("error moderando el grupo: %v", err)}, nil
	}
	p.emitWhatsAppGroupUpdated(ctx, client, groupJID)
	return &conduitv1.PluginManageGroupMemberResponse{Success: true}, nil
}

// buildInteractiveWhatsAppProto arma un ListMessage o ButtonsMessage saliente.
func buildInteractiveWhatsAppProto(req *conduitv1.PluginInteractiveRequest) (*waE2E.Message, error) {
	body := strings.TrimSpace(req.GetBody())
	if body == "" {
		return nil, fmt.Errorf("el cuerpo del mensaje interactivo es obligatorio")
	}
	switch strings.ToLower(strings.TrimSpace(req.GetKind())) {
	case "list":
		if len(req.GetSections()) == 0 {
			return nil, fmt.Errorf("las secciones son obligatorias para kind=list")
		}
		sections := make([]*waE2E.ListMessage_Section, 0, len(req.GetSections()))
		for _, sec := range req.GetSections() {
			rows := make([]*waE2E.ListMessage_Row, 0, len(sec.GetRows()))
			for _, row := range sec.GetRows() {
				rows = append(rows, &waE2E.ListMessage_Row{
					RowID:       proto.String(row.GetId()),
					Title:       proto.String(row.GetTitle()),
					Description: proto.String(row.GetDescription()),
				})
			}
			sections = append(sections, &waE2E.ListMessage_Section{
				Title: proto.String(sec.GetTitle()),
				Rows:  rows,
			})
		}
		title := strings.TrimSpace(req.GetTitle())
		if title == "" {
			title = body
		}
		list := &waE2E.ListMessage{
			Title:       proto.String(title),
			Description: proto.String(body),
			ButtonText:  proto.String("Ver opciones"),
			ListType:    waE2E.ListMessage_SINGLE_SELECT.Enum(),
			Sections:    sections,
		}
		if footer := strings.TrimSpace(req.GetFooter()); footer != "" {
			list.FooterText = proto.String(footer)
		}
		return &waE2E.Message{ListMessage: list}, nil
	case "buttons":
		if len(req.GetButtons()) == 0 {
			return nil, fmt.Errorf("los botones son obligatorios para kind=buttons")
		}
		buttons := make([]*waE2E.ButtonsMessage_Button, 0, len(req.GetButtons()))
		for _, b := range req.GetButtons() {
			buttons = append(buttons, &waE2E.ButtonsMessage_Button{
				ButtonID:   proto.String(b.GetId()),
				ButtonText: &waE2E.ButtonsMessage_Button_ButtonText{DisplayText: proto.String(b.GetText())},
				Type:       waE2E.ButtonsMessage_Button_RESPONSE.Enum(),
			})
		}
		header := strings.TrimSpace(req.GetTitle())
		if header == "" {
			header = body
		}
		msg := &waE2E.ButtonsMessage{
			Header:      &waE2E.ButtonsMessage_Text{Text: header},
			ContentText: proto.String(body),
			Buttons:     buttons,
		}
		if footer := strings.TrimSpace(req.GetFooter()); footer != "" {
			msg.FooterText = proto.String(footer)
		}
		return &waE2E.Message{ButtonsMessage: msg}, nil
	default:
		return nil, fmt.Errorf(`kind debe ser "buttons" o "list"`)
	}
}

// SendInteractiveMessage envía una lista o botones nativos de WhatsApp.
func (p *WhatsAppPlugin) SendInteractiveMessage(ctx context.Context, req *conduitv1.PluginInteractiveRequest) (*conduitv1.PluginInteractiveResponse, error) {
	client, err := p.connectedWhatsAppClient()
	if err != nil {
		return nil, err
	}
	msg, buildErr := buildInteractiveWhatsAppProto(req)
	if buildErr != nil {
		return &conduitv1.PluginInteractiveResponse{Success: false, ErrorMessage: buildErr.Error()}, nil
	}
	jid, parseErr := parseWhatsAppJID(req.GetRemoteChatId())
	if parseErr != nil {
		return &conduitv1.PluginInteractiveResponse{Success: false, ErrorMessage: parseErr.Error()}, nil
	}
	resp, err := client.SendMessage(ctx, jid, msg)
	if err != nil {
		return &conduitv1.PluginInteractiveResponse{Success: false, ErrorMessage: fmt.Sprintf("error enviando interactivo: %v", err)}, nil
	}
	return &conduitv1.PluginInteractiveResponse{Success: true, RemoteMessageId: resp.ID}, nil
}

// BlockContact bloquea o desbloquea un contacto de WhatsApp.
func (p *WhatsAppPlugin) BlockContact(ctx context.Context, req *conduitv1.PluginBlockContactRequest) (*conduitv1.PluginBlockContactResponse, error) {
	client, err := p.connectedWhatsAppClient()
	if err != nil {
		return nil, err
	}
	jid, parseErr := parseWhatsAppJID(req.GetRemoteId())
	if parseErr != nil {
		return &conduitv1.PluginBlockContactResponse{Success: false, ErrorMessage: parseErr.Error()}, nil
	}
	action := events.BlocklistChangeActionUnblock
	if req.GetBlocked() {
		action = events.BlocklistChangeActionBlock
	}
	if _, err := client.UpdateBlocklist(ctx, jid, action, ""); err != nil {
		return &conduitv1.PluginBlockContactResponse{Success: false, ErrorMessage: fmt.Sprintf("error actualizando el bloqueo: %v", err)}, nil
	}
	return &conduitv1.PluginBlockContactResponse{Success: true}, nil
}

// UpdateOwnProfile actualiza la bio de WhatsApp; el nombre público no se edita.
func (p *WhatsAppPlugin) UpdateOwnProfile(ctx context.Context, req *conduitv1.PluginUpdateOwnProfileRequest) (*conduitv1.PluginUpdateOwnProfileResponse, error) {
	client, err := p.connectedWhatsAppClient()
	if err != nil {
		return nil, err
	}
	if req.GetSetDisplayName() {
		return &conduitv1.PluginUpdateOwnProfileResponse{Success: false, ErrorMessage: "WhatsApp no permite cambiar el nombre de perfil desde este cliente"}, nil
	}
	if req.GetSetBio() {
		if err := client.SetStatusMessage(ctx, types.SetStatusInput{Text: proto.String(strings.TrimSpace(req.GetBio()))}); err != nil {
			return &conduitv1.PluginUpdateOwnProfileResponse{Success: false, ErrorMessage: fmt.Sprintf("error actualizando la bio: %v", err)}, nil
		}
	}
	return &conduitv1.PluginUpdateOwnProfileResponse{Success: true}, nil
}

// SubmitAuthStep informa que WhatsApp usa QR o código de teléfono por PairPhone,
// que no está conectado al flujo interactivo de este plugin.
func (p *WhatsAppPlugin) SubmitAuthStep(ctx context.Context, req *conduitv1.PluginSubmitAuthStepRequest) (*conduitv1.PluginSubmitAuthStepResponse, error) {
	return &conduitv1.PluginSubmitAuthStepResponse{
		Success:      false,
		ErrorMessage: "WhatsApp se vincula escaneando el código QR o con PairPhone; no hay un paso de autenticación pendiente",
	}, nil
}
