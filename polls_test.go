package main

import (
	"context"
	"path/filepath"
	"testing"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"github.com/cestila/ConduitOmniChat/sdk/pluginsdk"
	"go.mau.fi/whatsmeow/types"
)

// S4/B7: la encuesta y sus votos sobreviven a un reinicio (conduit_wa_polls).
func TestPollStorePersistsAcrossRestart(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "session.db")
	ctx := context.Background()
	sender := types.NewJID("5491100000000", types.DefaultUserServer)

	p1 := NewWhatsAppPlugin()
	if err := p1.ensurePollStore(ctx, dbPath); err != nil {
		t.Fatalf("ensurePollStore: %v", err)
	}
	pollProto := &conduitv1.ProtoPoll{
		Question:        "¿Plan?",
		SelectableCount: 1,
		Options:         []*conduitv1.ProtoPollOption{{Id: "0", Text: "Sí", VoteCount: 1}, {Id: "1", Text: "No"}},
	}
	p1.rememberPollMeta("poll-1", sender, pollProto)
	meta := p1.getPollMeta("poll-1")
	if meta == nil {
		t.Fatal("la encuesta debía quedar en memoria")
	}
	meta.recordVotes("me", []string{"Sí"})
	p1.persistPollVotes("poll-1", meta)

	// "Reinicio": nueva instancia sin memoria, mismo archivo de sesión.
	p2 := NewWhatsAppPlugin()
	if err := p2.ensurePollStore(ctx, dbPath); err != nil {
		t.Fatalf("ensurePollStore p2: %v", err)
	}
	restored := p2.getPollMeta("poll-1")
	if restored == nil {
		t.Fatal("la encuesta debía restaurarse desde conduit_wa_polls")
	}
	if restored.Question != "¿Plan?" || len(restored.OptionNames) != 2 || restored.OptionNames[0] != "Sí" {
		t.Fatalf("encuesta restaurada incorrecta: %+v", restored)
	}
	if got := restored.UserVotes["me"]; len(got) != 1 || got[0] != "Sí" {
		t.Fatalf("votos restaurados incorrectos: %+v", restored.UserVotes)
	}
}

// S4: GetPollVoters responde desde la caché persistente (por opción).
func TestGetPollVotersFromPersistedMeta(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "session.db")
	ctx := context.Background()
	p := NewWhatsAppPlugin()
	if err := p.ensurePollStore(ctx, dbPath); err != nil {
		t.Fatalf("ensurePollStore: %v", err)
	}
	pollProto := &conduitv1.ProtoPoll{
		Question:        "¿Plan?",
		SelectableCount: 2,
		Options:         []*conduitv1.ProtoPollOption{{Id: "0", Text: "Sí", VoteCount: 1}, {Id: "1", Text: "No", VoteCount: 0}},
	}
	p.rememberPollMeta("poll-voters", types.NewJID("1", types.DefaultUserServer), pollProto)
	meta := p.getPollMeta("poll-voters")
	meta.recordVotes("me", []string{"Sí"})
	p.persistPollVotes("poll-voters", meta)

	resp, err := p.GetPollVoters(ctx, &conduitv1.PluginGetPollVotersRequest{RemoteMessageId: "poll-voters", OptionId: "0"})
	if err != nil {
		t.Fatalf("GetPollVoters: %v", err)
	}
	if !resp.GetSuccess() || len(resp.GetVoters()) != 1 || resp.GetVoters()[0].GetUserId() != "me" {
		t.Fatalf("votantes inesperados: %+v", resp)
	}
	resp, _ = p.GetPollVoters(ctx, &conduitv1.PluginGetPollVotersRequest{RemoteMessageId: "poll-voters", OptionId: "1"})
	if len(resp.GetVoters()) != 0 {
		t.Fatalf("la opción 1 no debía tener votantes: %+v", resp.GetVoters())
	}
}

// Regresión deadlock en Connect(): ensurePollStoreLocked debe funcionar con p.mu tomado.
func TestEnsurePollStoreLockedDoesNotDeadlock(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "session.db")
	p := NewWhatsAppPlugin()
	p.mu.Lock()
	err := p.ensurePollStoreLocked(context.Background(), dbPath)
	hasDB := p.pollDB != nil
	p.mu.Unlock()
	if err != nil {
		t.Fatalf("ensurePollStoreLocked: %v", err)
	}
	if !hasDB {
		t.Fatal("p.pollDB debía quedar inicializado")
	}
}

// S4: el manifiesto declara poll_create; cerrar encuestas no está soportado.
func TestPollCapabilityAndCloseNotSupported(t *testing.T) {
	p := NewWhatsAppPlugin()
	manifest, err := p.GetManifest(context.Background(), &conduitv1.GetManifestRequest{})
	if err != nil {
		t.Fatalf("GetManifest: %v", err)
	}
	found := false
	for _, c := range manifest.GetCapabilities() {
		if c == pluginsdk.CapabilityPollCreate {
			found = true
		}
	}
	if !found {
		t.Fatalf("el manifiesto debe declarar %s: %v", pluginsdk.CapabilityPollCreate, manifest.GetCapabilities())
	}
	resp, err := p.ClosePoll(context.Background(), &conduitv1.PluginClosePollRequest{RemoteMessageId: "x"})
	if err != nil || resp.GetSuccess() {
		t.Fatalf("WhatsApp no permite cerrar encuestas: resp=%+v err=%v", resp, err)
	}
}
