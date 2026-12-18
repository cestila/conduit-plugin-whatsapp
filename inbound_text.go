package main

import (
	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	waProto "go.mau.fi/whatsmeow/binary/proto"
	"go.mau.fi/whatsmeow/types"
)

// firstNonEmpty devuelve el primer texto no vacío de la lista.
func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// extractWhatsAppText devuelve el texto visible de un mensaje entrante, incluidos
// los mensajes interactivos (botones, plantillas, listas) que traen su texto en
// campos propios y antes se descartaban por llegar con Conversation vacío.
func extractWhatsAppText(msg *waProto.Message) string {
	if msg == nil {
		return ""
	}
	msg = unwrapWhatsAppMessage(msg)
	if t := msg.GetConversation(); t != "" {
		return t
	}
	if ext := msg.GetExtendedTextMessage(); ext != nil && ext.GetText() != "" {
		return ext.GetText()
	}
	if b := msg.GetButtonsMessage(); b != nil {
		if t := firstNonEmpty(b.GetContentText(), b.GetText(), b.GetFooterText()); t != "" {
			return t
		}
	}
	if tpl := msg.GetTemplateMessage(); tpl != nil {
		if h := tpl.GetHydratedFourRowTemplate(); h != nil {
			if t := firstNonEmpty(h.GetHydratedContentText(), h.GetHydratedTitleText(), h.GetHydratedFooterText()); t != "" {
				return t
			}
		}
		if h := tpl.GetHydratedTemplate(); h != nil {
			if t := firstNonEmpty(h.GetHydratedContentText(), h.GetHydratedTitleText(), h.GetHydratedFooterText()); t != "" {
				return t
			}
		}
		if h := tpl.GetFourRowTemplate(); h != nil {
			if c := h.GetContent(); c != nil {
				if t := firstNonEmpty(c.GetFallbackLg(), c.GetDeterministicLg()); t != "" {
					return t
				}
			}
		}
		if im := tpl.GetInteractiveMessageTemplate(); im != nil {
			if t := interactiveMessageText(im); t != "" {
				return t
			}
		}
	}
	if im := msg.GetInteractiveMessage(); im != nil {
		if t := interactiveMessageText(im); t != "" {
			return t
		}
	}
	if lm := msg.GetListMessage(); lm != nil {
		if t := firstNonEmpty(lm.GetDescription(), lm.GetTitle(), lm.GetFooterText()); t != "" {
			return t
		}
	}
	return ""
}

// interactiveMessageText extrae el cuerpo (o encabezado) de un InteractiveMessage.
func interactiveMessageText(im *waProto.InteractiveMessage) string {
	if im == nil {
		return ""
	}
	if body := im.GetBody(); body != nil && body.GetText() != "" {
		return body.GetText()
	}
	if header := im.GetHeader(); header != nil {
		if text := header.GetTitle(); text != "" {
			return text
		}
		if text := header.GetSubtitle(); text != "" {
			return text
		}
	}
	if footer := im.GetFooter(); footer != nil && footer.GetText() != "" {
		return footer.GetText()
	}
	return ""
}

// buildPollCreationEvent construye el evento de una encuesta creada. Si la creó
// esta misma cuenta (IsFromMe), es un message.sent y no un message.received.
func buildPollCreationEvent(info *types.MessageInfo, chatJID types.JID, poll *conduitv1.ProtoPoll) *conduitv1.PluginEvent {
	if info == nil || poll == nil {
		return nil
	}
	eventType := "message.received"
	senderName := info.PushName
	if info.IsFromMe {
		eventType = "message.sent"
		senderName = "me"
	}
	return &conduitv1.PluginEvent{
		EventType:       eventType,
		RemoteMessageId: info.ID,
		RemoteSenderId:  chatJID.String(),
		SenderName:      senderName,
		Body:            poll.Question,
		SentAtUnix:      info.Timestamp.Unix(),
		ChatJid:         chatJID.String(),
		ParticipantId:   info.Sender.String(),
		ContentType:     "poll",
		Poll:            poll,
	}
}
