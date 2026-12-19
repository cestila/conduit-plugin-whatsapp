package main

import (
	"context"
	"strings"
	"testing"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"github.com/cestila/ConduitOmniChat/sdk/pluginsdk"
)

// S2/B2: cada cuenta usa su propia base de sesión; sin cuenta conserva session.db.
func TestSessionFileNamePerAccount(t *testing.T) {
	if got := whatsAppSessionFileName(""); got != "session.db" {
		t.Fatalf("cuenta vacía = %q, se esperaba session.db", got)
	}
	if got := whatsAppSessionFileName("acc-1"); got != "session-acc-1.db" {
		t.Fatalf("cuenta acc-1 = %q", got)
	}
	if got := whatsAppSessionFileName("cuenta rara/../x"); !strings.HasPrefix(got, "session-") || strings.Contains(got, "/") {
		t.Fatalf("el nombre debe sanear la cuenta: %q", got)
	}
	a := whatsAppSessionFileName("cuenta-a")
	b := whatsAppSessionFileName("cuenta-b")
	if a == b {
		t.Fatalf("dos cuentas no pueden compartir sesión: %q == %q", a, b)
	}
}

// S4/S7/S8: el manifiesto declara forward, typing y presence; ForwardMessage
// informa que WhatsApp no tiene reenvío nativo.
func TestPhase2CapabilitiesAndForwardFallback(t *testing.T) {
	p := NewWhatsAppPlugin()
	manifest, err := p.GetManifest(context.Background(), &conduitv1.GetManifestRequest{})
	if err != nil {
		t.Fatalf("GetManifest: %v", err)
	}
	have := map[string]bool{}
	for _, c := range manifest.GetCapabilities() {
		have[c] = true
	}
	for _, want := range []string{pluginsdk.CapabilityForward, pluginsdk.CapabilityTyping, pluginsdk.CapabilityPresence} {
		if !have[want] {
			t.Fatalf("falta capability %s: %v", want, manifest.GetCapabilities())
		}
	}
	resp, err := p.ForwardMessage(context.Background(), &conduitv1.PluginForwardMessageRequest{RemoteChatId: "x", RemoteMessageIds: []string{"1"}})
	if err != nil || resp.GetSuccess() {
		t.Fatalf("WhatsApp no debe fingir reenvío nativo: resp=%+v err=%v", resp, err)
	}
}
