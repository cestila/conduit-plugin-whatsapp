package main

import (
	"testing"
	"time"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	waProto "go.mau.fi/whatsmeow/binary/proto"
	"go.mau.fi/whatsmeow/types"
)

// B14: los mensajes interactivos traen el texto en campos propios, no en Conversation.
func TestExtractWhatsAppTextInteractiveMessages(t *testing.T) {
	str := func(s string) *string { return &s }

	cases := []struct {
		name string
		msg  *waProto.Message
		want string
	}{
		{"conversation", &waProto.Message{Conversation: str("hola")}, "hola"},
		{"extended", &waProto.Message{ExtendedTextMessage: &waProto.ExtendedTextMessage{Text: str("extendido")}}, "extendido"},
		{"buttons content text", &waProto.Message{ButtonsMessage: &waProto.ButtonsMessage{ContentText: str("cuerpo de botones")}}, "cuerpo de botones"},
		{"buttons header text", &waProto.Message{ButtonsMessage: &waProto.ButtonsMessage{Header: &waProto.ButtonsMessage_Text{Text: "encabezado"}}}, "encabezado"},
		{"template hydrated", &waProto.Message{TemplateMessage: &waProto.TemplateMessage{
			HydratedTemplate: &waProto.TemplateMessage_HydratedFourRowTemplate{HydratedContentText: str("plantilla")},
		}}, "plantilla"},
		{"interactive body", &waProto.Message{InteractiveMessage: &waProto.InteractiveMessage{
			Body: &waProto.InteractiveMessage_Body{Text: str("interactivo")},
		}}, "interactivo"},
		{"list description", &waProto.Message{ListMessage: &waProto.ListMessage{Description: str("lista")}}, "lista"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := extractWhatsAppText(tc.msg); got != tc.want {
				t.Fatalf("extractWhatsAppText() = %q, se esperaba %q", got, tc.want)
			}
		})
	}
	if got := extractWhatsAppText(nil); got != "" {
		t.Fatalf("nil debe devolver vacío, obtuvo %q", got)
	}
}

// B7: una encuesta creada por la propia cuenta es un message.sent, no un received.
func TestBuildPollCreationEventRespectsIsFromMe(t *testing.T) {
	poll := &conduitv1.ProtoPoll{Question: "¿Vamos?", Options: []*conduitv1.ProtoPollOption{{Text: "Sí"}, {Text: "No"}}}
	chat := types.NewJID("5491100000000", types.DefaultUserServer)
	now := time.Unix(1_700_000_000, 0)

	own := buildPollCreationEvent(&types.MessageInfo{
		MessageSource: types.MessageSource{Chat: chat, Sender: chat, IsFromMe: true},
		ID:            "m1",
		Timestamp:     now,
		PushName:      "Yo",
	}, chat, poll)
	if own == nil || own.EventType != "message.sent" {
		t.Fatalf("encuesta propia debía ser message.sent, obtuvo %+v", own)
	}
	if own.SenderName != "me" {
		t.Fatalf("SenderName = %q, se esperaba me", own.SenderName)
	}

	other := buildPollCreationEvent(&types.MessageInfo{
		MessageSource: types.MessageSource{Chat: chat, Sender: chat, IsFromMe: false},
		ID:            "m2",
		Timestamp:     now,
		PushName:      "Ana",
	}, chat, poll)
	if other == nil || other.EventType != "message.received" {
		t.Fatalf("encuesta ajena debía ser message.received, obtuvo %+v", other)
	}
	if other.SenderName != "Ana" {
		t.Fatalf("SenderName = %q, se esperaba Ana", other.SenderName)
	}
}
