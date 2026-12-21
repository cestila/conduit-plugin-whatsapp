package main

import (
	"context"
	"testing"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow/appstate"
	"go.mau.fi/whatsmeow/proto/waSyncAction"
	"go.mau.fi/whatsmeow/types"
)

func TestBuildConversationStatePatches(t *testing.T) {
	jid := types.NewJID("5551234", types.DefaultUserServer)
	req := &conduitv1.PluginConversationStateRequest{
		Archived: true, SetArchived: true,
		MutedUntilUnix: 1900000000, SetMuted: true,
		Pinned: true, SetPinned: true,
		UnreadMarked: true, SetUnreadMarked: true,
		DisappearingTtlSeconds: 86400, SetDisappearingTtl: true,
	}
	patches := buildConversationStatePatches(jid, req)
	// 4 patches: archivar, silenciar, fijar y marcar leído; TTL no tiene patch.
	if len(patches) != 4 {
		t.Fatalf("esperaba 4 patches, obtuvo %d", len(patches))
	}
	for _, p := range patches {
		if len(p.Mutations) == 0 {
			t.Fatalf("patch sin mutaciones: %+v", p)
		}
		for _, m := range p.Mutations {
			if len(m.Index) != 2 || m.Index[1] != jid.String() {
				t.Fatalf("índice de mutación inválido para %v: %+v", jid, m.Index)
			}
		}
	}
	// Archivar además despinea: el patch de archivo tiene dos mutaciones.
	if len(patches[0].Mutations) != 2 {
		t.Fatalf("archivar debía generar 2 mutaciones (archive + unpin), tuvo %d", len(patches[0].Mutations))
	}
	if patches[0].Type != appstate.WAPatchRegularLow {
		t.Fatalf("archivar es patch regular low, obtuvo %v", patches[0].Type)
	}
	// El silencio puntual se envía en milisegundos.
	mute := patches[1].Mutations[0].Value.GetMuteAction()
	if mute == nil || !mute.GetMuted() || mute.GetMuteEndTimestamp() != 1900000000*1000 {
		t.Fatalf("mute action inválido: %+v", mute)
	}
	// Marcar no leído equivale a read=false.
	markRead := patches[3].Mutations[0].Value.GetMarkChatAsReadAction()
	if markRead == nil || markRead.GetRead() {
		t.Fatalf("mark as read action inválido: %+v", markRead)
	}

	// Sin flags "set" no se genera ningún patch.
	empty := buildConversationStatePatches(jid, &conduitv1.PluginConversationStateRequest{Archived: true, Pinned: true})
	if len(empty) != 0 {
		t.Fatalf("sin set_* no debía generar patches, generó %d", len(empty))
	}

	// Mute forever (-1): muted con timestamp -1.
	forever := buildConversationStatePatches(jid, &conduitv1.PluginConversationStateRequest{MutedUntilUnix: -1, SetMuted: true})
	if len(forever) != 1 {
		t.Fatalf("mute forever debía generar 1 patch, generó %d", len(forever))
	}
	action := forever[0].Mutations[0].Value.GetMuteAction()
	if action == nil || !action.GetMuted() || action.GetMuteEndTimestamp() != -1 {
		t.Fatalf("mute forever inválido: %+v", action)
	}

	// Desilenciar: muted=false.
	unmute := buildConversationStatePatches(jid, &conduitv1.PluginConversationStateRequest{MutedUntilUnix: 0, SetMuted: true})
	if len(unmute) != 1 || unmute[0].Mutations[0].Value.GetMuteAction().GetMuted() {
		t.Fatalf("unmute inválido: %+v", unmute)
	}
	_ = waSyncAction.SyncActionValue{}
}

func TestDeleteConversationClearOnlyRejected(t *testing.T) {
	p := NewWhatsAppPlugin()
	resp, err := p.DeleteConversation(context.Background(), &conduitv1.PluginDeleteConversationRequest{
		RemoteChatId: "5551234@s.whatsapp.net",
		ClearOnly:    true,
	})
	if err != nil {
		t.Fatalf("error inesperado: %v", err)
	}
	if resp.GetSuccess() {
		t.Fatal("ClearOnly no debe eliminar el chat entero en WhatsApp")
	}
	if resp.GetErrorMessage() == "" {
		t.Fatal("se esperaba mensaje explicativo cuando ClearOnly es true")
	}
}
