package main

import (
	"context"
	"time"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow/proto/waE2E"
	"go.mau.fi/whatsmeow/types/events"
)

// statusUpdateFromMessage arma un StatusUpdate de solo lectura a partir de un
// mensaje de status@broadcast.
func (p *WhatsAppPlugin) statusUpdateFromMessage(v *events.Message) *conduitv1.StatusUpdate {
	if v == nil || v.Message == nil {
		return nil
	}
	sender := v.Info.Sender
	senderName := p.resolveContactName(context.Background(), sender, v.Info.PushName)
	if senderName == "" {
		senderName = sender.User
	}
	st := &conduitv1.StatusUpdate{
		Id:            "wa-status:" + v.Info.ID,
		Provider:      "whatsapp",
		RemoteJid:     sender.String(),
		SenderName:    senderName,
		ContentType:   "text",
		PostedAtUnix:  v.Info.Timestamp.Unix(),
		ExpiresAtUnix: v.Info.Timestamp.Add(24 * time.Hour).Unix(),
		IsOwn:         v.Info.IsFromMe,
	}
	msg := v.Message
	if img := msg.GetImageMessage(); img != nil {
		st.ContentType = "image"
		st.Text = img.GetCaption()
		st.MediaPath = ""
		return st
	}
	if vid := msg.GetVideoMessage(); vid != nil {
		st.ContentType = "video"
		st.Text = vid.GetCaption()
		return st
	}
	if txt := msg.GetExtendedTextMessage(); txt != nil {
		st.Text = txt.GetText()
		if bg := txt.GetBackgroundArgb(); bg != 0 {
			st.BackgroundColor = formatARGB(bg)
		}
		return st
	}
	if conv := msg.GetConversation(); conv != "" {
		st.Text = conv
		return st
	}
	_ = waE2E.Message{}
	return st
}

func formatARGB(v uint32) string {
	return "#" + formatHex(v&0xFFFFFF)
}

func formatHex(v uint32) string {
	const digits = "0123456789abcdef"
	out := make([]byte, 6)
	for i := 5; i >= 0; i-- {
		out[i] = digits[v&0xF]
		v >>= 4
	}
	return string(out)
}
