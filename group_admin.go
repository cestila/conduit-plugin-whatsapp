package main

import (
	"context"
	"fmt"
	"strings"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// groupAdminAPI reúne las operaciones de whatsmeow que necesita la administración de
// grupos. Permite usar el cliente real en producción y un doble en los tests.
type groupAdminAPI interface {
	IsConnected() bool
	GetGroupInfo(ctx context.Context, jid types.JID) (*types.GroupInfo, error)
	UpdateGroupParticipants(ctx context.Context, jid types.JID, participantChanges []types.JID, action whatsmeow.ParticipantChange) ([]types.GroupParticipant, error)
	LeaveGroup(ctx context.Context, jid types.JID) error
}

func (p *WhatsAppPlugin) groupOps() groupAdminAPI {
	if p.groupAdminOps != nil {
		return p.groupAdminOps
	}
	// p.client se reemplaza al conectar/desconectar: se lee bajo el lock, igual que el
	// resto del plugin, para que una mutación no opere sobre un cliente viejo.
	p.mu.RLock()
	defer p.mu.RUnlock()
	if p.client == nil {
		return nil
	}
	return p.client
}

// GroupAdmin ejecuta una mutación de miembros en el grupo y devuelve el snapshot
// refrescado por el proveedor. Un rechazo del proveedor se informa en la respuesta
// (success=false + error_message) para que el core conserve su estado local; sólo los
// fallos del propio plugin se devuelven como error gRPC.
func (p *WhatsAppPlugin) GroupAdmin(ctx context.Context, req *conduitv1.PluginGroupAdminRequest) (*conduitv1.PluginGroupAdminResponse, error) {
	ops := p.groupOps()
	if ops == nil {
		return nil, status.Error(codes.FailedPrecondition, "whatsapp no está conectado")
	}
	if !ops.IsConnected() {
		return nil, status.Error(codes.Unavailable, "whatsapp no está conectado")
	}

	groupJID, err := parseGroupChatID(req.GetChatId())
	if err != nil {
		return nil, err
	}

	op := req.GetOp()
	if op == conduitv1.GroupAdminOp_GROUP_ADMIN_OP_LEAVE {
		if err := ops.LeaveGroup(ctx, groupJID); err != nil {
			return &conduitv1.PluginGroupAdminResponse{
				Success:      false,
				ErrorMessage: fmt.Sprintf("error saliendo del grupo de WhatsApp: %v", err),
			}, nil
		}
		// El usuario ya no pertenece al grupo: no hay participantes ni rol propio.
		return &conduitv1.PluginGroupAdminResponse{Success: true}, nil
	}

	action, ok := participantChangeForOp(op)
	if !ok {
		return nil, status.Errorf(codes.InvalidArgument, "operación de administración de grupo desconocida: %v", op)
	}

	remoteID := strings.TrimSpace(req.GetRemoteId())
	if remoteID == "" {
		return nil, status.Errorf(codes.InvalidArgument, "remote_id es obligatorio para %s", groupAdminOpLabel(op))
	}
	targetJID, err := types.ParseJID(remoteID)
	if err != nil {
		return nil, status.Errorf(codes.InvalidArgument, "remote_id inválido %q: %v", remoteID, err)
	}

	if _, err := ops.UpdateGroupParticipants(ctx, groupJID, []types.JID{targetJID.ToNonAD()}, action); err != nil {
		return &conduitv1.PluginGroupAdminResponse{
			Success:      false,
			ErrorMessage: fmt.Sprintf("error %s en el grupo de WhatsApp: %v", groupAdminOpLabel(op), err),
		}, nil
	}

	info, err := ops.GetGroupInfo(ctx, groupJID)
	if err != nil {
		// La mutación ya fue confirmada por el proveedor, pero sin el snapshot el core
		// no puede persistir el estado nuevo: se informa como fallo del plugin.
		return nil, status.Errorf(codes.Unavailable, "no se pudo refrescar el grupo tras la acción: %v", err)
	}

	snapshot := p.groupInfoSnapshot(ctx, groupJID, info)
	return &conduitv1.PluginGroupAdminResponse{
		Success:      true,
		Title:        snapshot.GetTitle(),
		Description:  snapshot.GetDescription(),
		AvatarUrl:    snapshot.GetAvatarUrl(),
		Participants: snapshot.GetParticipants(),
		SelfRole:     snapshot.GetSelfRole(),
	}, nil
}

func parseGroupChatID(raw string) (types.JID, error) {
	chatID := strings.TrimSpace(raw)
	if chatID == "" {
		return types.JID{}, status.Error(codes.InvalidArgument, "chat_id es obligatorio")
	}
	groupJID, err := types.ParseJID(chatID)
	if err != nil {
		return types.JID{}, status.Errorf(codes.InvalidArgument, "chat_id inválido %q: %v", chatID, err)
	}
	if groupJID.Server != types.GroupServer {
		return types.JID{}, status.Errorf(codes.InvalidArgument, "chat_id %q no es un grupo", chatID)
	}
	return groupJID, nil
}

func participantChangeForOp(op conduitv1.GroupAdminOp) (whatsmeow.ParticipantChange, bool) {
	switch op {
	case conduitv1.GroupAdminOp_GROUP_ADMIN_OP_ADD:
		return whatsmeow.ParticipantChangeAdd, true
	case conduitv1.GroupAdminOp_GROUP_ADMIN_OP_REMOVE:
		return whatsmeow.ParticipantChangeRemove, true
	case conduitv1.GroupAdminOp_GROUP_ADMIN_OP_PROMOTE:
		return whatsmeow.ParticipantChangePromote, true
	case conduitv1.GroupAdminOp_GROUP_ADMIN_OP_DEMOTE:
		return whatsmeow.ParticipantChangeDemote, true
	default:
		return "", false
	}
}

func groupAdminOpLabel(op conduitv1.GroupAdminOp) string {
	switch op {
	case conduitv1.GroupAdminOp_GROUP_ADMIN_OP_ADD:
		return "agregando un miembro"
	case conduitv1.GroupAdminOp_GROUP_ADMIN_OP_REMOVE:
		return "quitando un miembro"
	case conduitv1.GroupAdminOp_GROUP_ADMIN_OP_PROMOTE:
		return "promoviendo un miembro"
	case conduitv1.GroupAdminOp_GROUP_ADMIN_OP_DEMOTE:
		return "degradando un miembro"
	case conduitv1.GroupAdminOp_GROUP_ADMIN_OP_LEAVE:
		return "saliendo del grupo"
	default:
		return "administrando el grupo"
	}
}
