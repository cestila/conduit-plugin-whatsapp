package main

import (
	"strings"
	"testing"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow"
	waProto "go.mau.fi/whatsmeow/proto/waE2E"
)

func TestNormalizeWaveformBytes(t *testing.T) {
	if got := normalizeWaveformBytes(nil); got != nil {
		t.Fatalf("nil debía quedar nil, got %v", got)
	}
	if got := normalizeWaveformBytes([]byte{0, 31}); len(got) != 2 || got[0] != 0 || got[1] != 100 {
		t.Fatalf("escala 0..31 debe llevar a 0..100: %v", got)
	}
	if got := normalizeWaveformBytes([]byte{0, 100, 150}); len(got) != 3 || got[1] != 100 || got[2] != 100 {
		t.Fatalf("valores >100 deben recortarse: %v", got)
	}
}

func TestBuildOutgoingLocationAndContactMessages(t *testing.T) {
	loc := &conduitv1.ProtoLocation{Latitude: -34.6, Longitude: -58.38, Title: "Centro", Address: "CABA"}
	locMsg := buildOutgoingLocationMessage(loc)
	lm := locMsg.GetLocationMessage()
	if lm == nil || lm.GetDegreesLatitude() != -34.6 || lm.GetDegreesLongitude() != -58.38 || lm.GetName() != "Centro" || lm.GetAddress() != "CABA" {
		t.Fatalf("LocationMessage inesperado: %+v", lm)
	}

	contactMsg := buildOutgoingContactMessage(&conduitv1.ProtoSharedContact{DisplayName: "Ana Pérez", PhoneNumber: "+5491100000001"})
	cm := contactMsg.GetContactMessage()
	if cm == nil || cm.GetDisplayName() != "Ana Pérez" {
		t.Fatalf("ContactMessage inesperado: %+v", cm)
	}
	if !strings.Contains(cm.GetVcard(), "FN:Ana Pérez") || !strings.Contains(cm.GetVcard(), "TEL;TYPE=CELL:+5491100000001") {
		t.Fatalf("vcard generada incompleta: %q", cm.GetVcard())
	}
	given := buildOutgoingContactMessage(&conduitv1.ProtoSharedContact{DisplayName: "X", Vcard: "BEGIN:VCARD\nEND:VCARD"})
	if given.GetContactMessage().GetVcard() != "BEGIN:VCARD\nEND:VCARD" {
		t.Fatalf("debe respetar la vcard provista")
	}

	parsed := parseWhatsAppContact(&waProto.ContactMessage{DisplayName: protoStr("Beto"), Vcard: protoStr("BEGIN:VCARD\nTEL;TYPE=CELL:+54112222\nEND:VCARD")})
	if parsed.GetPhoneNumber() != "+54112222" || parsed.GetDisplayName() != "Beto" {
		t.Fatalf("parseWhatsAppContact no extrajo teléfono: %+v", parsed)
	}
}

func protoStr(v string) *string { return &v }

func TestBuildMediaMessageRichMetadataAndViewOnce(t *testing.T) {
	upload := whatsmeow.UploadResponse{URL: "https://mmg", DirectPath: "/d"}
	audMsg := buildMediaMessage(upload, "audio/ogg; codecs=opus", "nota.ogg", "", &conduitv1.OutgoingAttachment{IsVoice: true, DurationSeconds: 9})
	aud := audMsg.GetAudioMessage()
	if aud == nil || !aud.GetPTT() || aud.GetSeconds() != 9 {
		t.Fatalf("audio saliente sin metadata rica: %+v", aud)
	}
	vidMsg := buildMediaMessage(upload, "video/mp4", "g.mp4", "cap", &conduitv1.OutgoingAttachment{Width: 640, Height: 360, DurationSeconds: 4, IsAnimated: true})
	vid := vidMsg.GetVideoMessage()
	if vid == nil || !vid.GetGifPlayback() || vid.GetWidth() != 640 || vid.GetHeight() != 360 || vid.GetSeconds() != 4 || vid.GetCaption() != "cap" {
		t.Fatalf("video animado sin metadata rica: %+v", vid)
	}
	voMsg := buildMediaMessage(upload, "image/jpeg", "f.jpg", "", &conduitv1.OutgoingAttachment{Width: 10, Height: 20, ViewOnce: true})
	if voMsg.GetViewOnceMessageV2() == nil || voMsg.GetViewOnceMessageV2().GetMessage().GetImageMessage() == nil {
		t.Fatalf("view-once debía envolver la imagen en ViewOnceMessageV2: %+v", voMsg)
	}
}
