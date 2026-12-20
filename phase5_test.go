package main

import (
	"testing"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
)

func TestWhatsAppInviteCode(t *testing.T) {
	cases := map[string]string{
		"https://chat.whatsapp.com/ABC123":   "ABC123",
		"https://chat.whatsapp.com/ABC123?x": "ABC123",
		"ABC123":                             "ABC123",
		"":                                   "",
	}
	for in, want := range cases {
		if got := whatsAppInviteCode(in); got != want {
			t.Errorf("whatsAppInviteCode(%q) = %q; want %q", in, got, want)
		}
	}
}

func TestBuildInteractiveWhatsAppProto(t *testing.T) {
	listMsg, err := buildInteractiveWhatsAppProto(&conduitv1.PluginInteractiveRequest{
		Kind: "list", Title: "Menú", Body: "Elegí una opción", Footer: "pie",
		Sections: []*conduitv1.PluginInteractiveSection{{
			Title: "Sección 1",
			Rows:  []*conduitv1.PluginInteractiveRow{{Id: "r1", Title: "Opción 1", Description: "detalle"}},
		}},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if listMsg.GetListMessage() == nil || listMsg.GetListMessage().GetTitle() != "Menú" || len(listMsg.GetListMessage().GetSections()) != 1 || listMsg.GetListMessage().GetSections()[0].GetRows()[0].GetRowID() != "r1" {
		t.Fatalf("ListMessage inesperado: %+v", listMsg.GetListMessage())
	}
	if listMsg.GetListMessage().GetSections()[0].GetRows()[0].GetDescription() != "detalle" {
		t.Fatal("descripción de fila perdida")
	}

	btnMsg, err := buildInteractiveWhatsAppProto(&conduitv1.PluginInteractiveRequest{
		Kind: "buttons", Body: "¿Confirmás?", Footer: "pie",
		Buttons: []*conduitv1.PluginInteractiveButton{{Id: "b1", Text: "Sí"}, {Id: "b2", Text: "No"}},
	})
	if err != nil {
		t.Fatalf("buttons: %v", err)
	}
	bm := btnMsg.GetButtonsMessage()
	if bm == nil || bm.GetContentText() != "¿Confirmás?" || len(bm.GetButtons()) != 2 || bm.GetButtons()[0].GetButtonID() != "b1" || bm.GetButtons()[1].GetButtonText().GetDisplayText() != "No" {
		t.Fatalf("ButtonsMessage inesperado: %+v", bm)
	}
	if _, err := buildInteractiveWhatsAppProto(&conduitv1.PluginInteractiveRequest{Kind: "buttons", Body: "x"}); err == nil {
		t.Fatal("buttons sin botones debía fallar")
	}
	if _, err := buildInteractiveWhatsAppProto(&conduitv1.PluginInteractiveRequest{Kind: "list", Body: "x"}); err == nil {
		t.Fatal("list sin secciones debía fallar")
	}
	if _, err := buildInteractiveWhatsAppProto(&conduitv1.PluginInteractiveRequest{Kind: "otro", Body: "x"}); err == nil {
		t.Fatal("kind inválido debía fallar")
	}
}
