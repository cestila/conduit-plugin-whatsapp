package main

import (
	"context"
	"testing"
	"time"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
	"google.golang.org/protobuf/proto"
)

func TestParseWhatsAppEventAndCallLog(t *testing.T) {
	evMsg := &waProto.EventMessage{
		Name:        proto.String("Cumpleaños"),
		Description: proto.String("Traer torta"),
		StartTime:   proto.Int64(1800000000),
		EndTime:     proto.Int64(1800003600),
		JoinLink:    proto.String("https://chat.whatsapp.com/abc"),
		IsCanceled:  proto.Bool(false),
		Location: &waProto.LocationMessage{
			Name:             proto.String("Casa"),
			DegreesLatitude:  proto.Float64(-34.6),
			DegreesLongitude: proto.Float64(-58.38),
		},
	}
	ev := parseWhatsAppEvent(evMsg)
	if ev == nil || ev.Name != "Cumpleaños" || ev.Description != "Traer torta" || ev.StartAtUnix != 1800000000 || ev.EndAtUnix != 1800003600 || ev.JoinLink != "https://chat.whatsapp.com/abc" || ev.LocationName != "Casa" || ev.Latitude != -34.6 || ev.Longitude != -58.38 {
		t.Fatalf("evento WA parseado incorrecto: %+v", ev)
	}
	canceled := parseWhatsAppEvent(&waProto.EventMessage{Name: proto.String("X"), IsCanceled: proto.Bool(true)})
	if canceled == nil || !canceled.IsCanceled {
		t.Fatalf("evento cancelado no reflejado: %+v", canceled)
	}
	if parseWhatsAppEvent(nil) != nil {
		t.Fatal("nil debía devolver nil")
	}

	state, duration, video, summary := parseWhatsAppCallLog(&waProto.CallLogMessage{
		IsVideo:      proto.Bool(true),
		CallOutcome:  waProto.CallLogMessage_MISSED.Enum(),
		DurationSecs: proto.Int64(0),
	})
	if state != "missed" || duration != 0 || !video || summary != "Videollamada perdida" {
		t.Fatalf("llamada perdida mal parseada: %s %d %v %q", state, duration, video, summary)
	}
	state, duration, _, summary = parseWhatsAppCallLog(&waProto.CallLogMessage{
		CallOutcome:  waProto.CallLogMessage_CONNECTED.Enum(),
		DurationSecs: proto.Int64(42),
	})
	if state != "ended" || duration != 42 || summary != "Llamada · 42 s" {
		t.Fatalf("llamada conectada mal parseada: %s %d %q", state, duration, summary)
	}
}

func TestListStatusesAndEventRsvp(t *testing.T) {
	p := NewWhatsAppPlugin()
	now := time.Now().Unix()
	p.statuses = []*conduitv1.StatusUpdate{
		{Id: "st-live", Provider: "whatsapp", RemoteJid: "u1", SenderName: "Ana", Text: "Hoy", ContentType: "text", PostedAtUnix: now, ExpiresAtUnix: now + 3600},
		{Id: "st-old", Provider: "whatsapp", RemoteJid: "u2", SenderName: "Viejo", Text: "Ayer", ContentType: "text", PostedAtUnix: now - 7200, ExpiresAtUnix: now - 3600},
	}
	resp, err := p.ListStatuses(context.Background(), &conduitv1.PluginListStatusesRequest{AccountId: "acc1"})
	if err != nil || len(resp.GetStatuses()) != 1 || resp.GetStatuses()[0].GetId() != "st-live" || resp.GetStatuses()[0].GetAccountId() != "acc1" {
		t.Fatalf("ListStatuses: %v %+v", err, resp.GetStatuses())
	}
	rsvp, err := p.SendEventRsvp(context.Background(), &conduitv1.PluginEventRsvpRequest{Response: "going"})
	if err != nil || rsvp.GetSuccess() {
		t.Fatalf("RSVP WA debía informar limitación sin error gRPC: %v %+v", err, rsvp)
	}
	if rsvp.GetErrorMessage() == "" {
		t.Fatal("RSVP WA debía explicar el motivo")
	}
	bad, err := p.SendEventRsvp(context.Background(), &conduitv1.PluginEventRsvpRequest{Response: "talvez"})
	if err != nil || bad.GetSuccess() || bad.GetErrorMessage() == "" {
		t.Fatalf("respuesta inválida debía rechazarse: %v %+v", err, bad)
	}
}
