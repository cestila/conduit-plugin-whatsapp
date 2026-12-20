package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

func (p *WhatsAppPlugin) newsletterDisplayName(ctx context.Context, jid types.JID) string {
	client, err := p.connectedWhatsAppClient()
	if err != nil || client == nil {
		return jid.User
	}
	info, err := client.GetNewsletterInfo(ctx, jid)
	if err != nil || info == nil {
		return jid.User
	}
	if name := strings.TrimSpace(info.ThreadMeta.Name.Text); name != "" {
		return name
	}
	return jid.User
}

// communityParent devuelve el JID del grupo/comunidad padre si el grupo pertenece a una.
func (p *WhatsAppPlugin) communityParent(ctx context.Context, jid types.JID) string {
	if jid.Server != types.GroupServer {
		return ""
	}
	if cached, ok := p.communityCache.Load(jid.String()); ok {
		return cached.(string)
	}
	client, err := p.connectedWhatsAppClient()
	if err != nil || client == nil {
		return ""
	}
	info, err := client.GetGroupInfo(ctx, jid)
	parent := ""
	if err == nil && info != nil && !info.LinkedParentJID.IsEmpty() {
		parent = info.LinkedParentJID.String()
	}
	p.communityCache.Store(jid.String(), parent)
	return parent
}

// parseWhatsAppEvent convierte un EventMessage entrante en ProtoEvent.
func parseWhatsAppEvent(ev *waE2E.EventMessage) *conduitv1.ProtoEvent {
	if ev == nil {
		return nil
	}
	out := &conduitv1.ProtoEvent{
		Name:        strings.TrimSpace(ev.GetName()),
		Description: strings.TrimSpace(ev.GetDescription()),
		StartAtUnix: ev.GetStartTime(),
		EndAtUnix:   ev.GetEndTime(),
		JoinLink:    strings.TrimSpace(ev.GetJoinLink()),
		IsCanceled:  ev.GetIsCanceled(),
	}
	if loc := ev.GetLocation(); loc != nil {
		out.LocationName = strings.TrimSpace(loc.GetName())
		out.Latitude = loc.GetDegreesLatitude()
		out.Longitude = loc.GetDegreesLongitude()
	}
	return out
}

// parseWhatsAppCallLog convierte un CallLogMessage entrante en un evento call.event.
func parseWhatsAppCallLog(call *waE2E.CallLogMessage) (state string, duration int32, video bool, summary string) {
	if call == nil {
		return "", 0, false, ""
	}
	duration = int32(call.GetDurationSecs())
	video = call.GetIsVideo()
	kind := "Llamada"
	if video {
		kind = "Videollamada"
	}
	outcome := call.GetCallOutcome()
	switch outcome {
	case waE2E.CallLogMessage_MISSED, waE2E.CallLogMessage_SILENCED_BY_DND, waE2E.CallLogMessage_SILENCED_UNKNOWN_CALLER, waE2E.CallLogMessage_REJECTED:
		state = "missed"
		summary = kind + " perdida"
	case waE2E.CallLogMessage_CONNECTED, waE2E.CallLogMessage_ONGOING:
		if duration > 0 {
			state = "ended"
			summary = fmt.Sprintf("%s · %d s", kind, duration)
		} else {
			state = "incoming"
			summary = kind + " entrante"
		}
	default:
		state = "missed"
		summary = kind + " perdida"
	}
	return state, duration, video, summary
}

// SendEventRsvp informa que WhatsApp requiere cifrar el RSVP con el payload
// EncEventResponseMessage, que whatsmeow no expone para construcción saliente.
func (p *WhatsAppPlugin) SendEventRsvp(ctx context.Context, req *conduitv1.PluginEventRsvpRequest) (*conduitv1.PluginEventRsvpResponse, error) {
	response := strings.ToLower(strings.TrimSpace(req.GetResponse()))
	switch response {
	case "going", "not_going", "maybe":
	default:
		return &conduitv1.PluginEventRsvpResponse{Success: false, ErrorMessage: fmt.Sprintf(`respuesta inválida: %q`, req.GetResponse())}, nil
	}
	return &conduitv1.PluginEventRsvpResponse{
		Success:      false,
		ErrorMessage: "WhatsApp exige cifrar el RSVP en EncEventResponseMessage, que whatsmeow no expone para envío; el evento se muestra en modo lectura",
	}, nil
}

// ListStatuses devuelve los estados capturados de status@broadcast (solo lectura).
func (p *WhatsAppPlugin) ListStatuses(ctx context.Context, req *conduitv1.PluginListStatusesRequest) (*conduitv1.PluginListStatusesResponse, error) {
	p.statusMu.RLock()
	defer p.statusMu.RUnlock()
	out := make([]*conduitv1.StatusUpdate, 0, len(p.statuses))
	now := time.Now().Unix()
	for _, st := range p.statuses {
		if st.GetExpiresAtUnix() > 0 && st.GetExpiresAtUnix() <= now {
			continue
		}
		cp := proto.Clone(st).(*conduitv1.StatusUpdate)
		if req.GetAccountId() != "" {
			cp.AccountId = req.GetAccountId()
		}
		out = append(out, cp)
	}
	return &conduitv1.PluginListStatusesResponse{Statuses: out}, nil
}

// appendStatus guarda un estado en memoria y emite status.update al core.
func (p *WhatsAppPlugin) appendStatus(st *conduitv1.StatusUpdate) {
	if st == nil {
		return
	}
	p.statusMu.Lock()
	p.statuses = append(p.statuses, st)
	p.statusMu.Unlock()
	select {
	case p.eventCh <- &conduitv1.PluginEvent{
		EventType:       "status.update",
		RemoteMessageId: st.GetId(),
		RemoteSenderId:  st.GetRemoteJid(),
		Body:            st.GetText(),
		SentAtUnix:      st.GetPostedAtUnix(),
		SenderName:      st.GetSenderName(),
		Status:          st,
	}:
	default:
	}
}

var _ = codes.InvalidArgument
var _ = status.Error
