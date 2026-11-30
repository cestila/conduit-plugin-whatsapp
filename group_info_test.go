package main

import (
	"context"
	"testing"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func identityCanonicalizer(jid types.JID) types.JID { return jid }

func jid(t *testing.T, raw string) types.JID {
	t.Helper()
	parsed, err := types.ParseJID(raw)
	if err != nil {
		t.Fatalf("jid inválido %q: %v", raw, err)
	}
	return parsed
}

// El mapeo de whatsmeow a la respuesta del panel conserva roles, marca al usuario propio y
// usa la misma convención de remote_id que SyncContacts (JID canónico completo).
func TestBuildGroupInfoResponseMapsMembers(t *testing.T) {
	selfJID := jid(t, "5491100000000@s.whatsapp.net")
	info := &types.GroupInfo{
		JID: jid(t, "120363000000000000@g.us"),
		GroupName: types.GroupName{
			Name: "Familia",
		},
		GroupTopic: types.GroupTopic{
			Topic: "Los sábados hay asado",
		},
		Participants: []types.GroupParticipant{
			{JID: jid(t, "5491100000001@s.whatsapp.net"), IsSuperAdmin: true},
			{JID: jid(t, "5491100000002@s.whatsapp.net"), IsAdmin: true},
			{JID: jid(t, "5491100000003@s.whatsapp.net")},
			{JID: selfJID},
			{JID: jid(t, "0@lid"), PhoneNumber: jid(t, "5491100000004@s.whatsapp.net"), DisplayName: "Anónimo"},
		},
		ParticipantCount: 5,
	}

	resp := buildGroupInfoResponse(info, selfJID, "https://cdn/grupo.png", identityCanonicalizer)

	if resp.GetTitle() != "Familia" {
		t.Fatalf("title inesperado: %q", resp.GetTitle())
	}
	if resp.GetDescription() != "Los sábados hay asado" {
		t.Fatalf("description inesperada: %q", resp.GetDescription())
	}
	if resp.GetAvatarUrl() != "https://cdn/grupo.png" {
		t.Fatalf("avatar inesperado: %q", resp.GetAvatarUrl())
	}
	if got := len(resp.GetParticipants()); got != 5 {
		t.Fatalf("se esperaban 5 participantes, obtenidos %d", got)
	}
	if got := resp.GetSelfRole(); got != "member" {
		t.Fatalf("self_role esperado member, obtenido %q", got)
	}

	byRemote := map[string]*conduitv1.PluginGroupParticipant{}
	for _, p := range resp.GetParticipants() {
		byRemote[p.GetRemoteId()] = p
	}

	owner := byRemote["5491100000001@s.whatsapp.net"]
	if owner == nil || owner.GetRole() != "owner" {
		t.Fatalf("el superadmin debía mapear a owner: %+v", owner)
	}
	if owner.GetPhone() != "+5491100000001" {
		t.Fatalf("teléfono esperado +5491100000001, obtenido %q", owner.GetPhone())
	}
	admin := byRemote["5491100000002@s.whatsapp.net"]
	if admin == nil || admin.GetRole() != "admin" {
		t.Fatalf("el admin debía mapear a admin: %+v", admin)
	}
	member := byRemote["5491100000003@s.whatsapp.net"]
	if member == nil || member.GetRole() != "member" {
		t.Fatalf("el miembro debía mapear a member: %+v", member)
	}
	self := byRemote[selfJID.String()]
	if self == nil || !self.GetIsSelf() {
		t.Fatalf("el usuario propio debía marcarse is_self: %+v", self)
	}
	// Un participante anónimo (@lid) se resuelve al número cuando el proveedor lo expone.
	if byRemote["5491100000004@s.whatsapp.net"] == nil {
		t.Fatalf("el participante LID debía usar su teléfono canónico: %+v", resp.GetParticipants())
	}
}

// Un grupo sin miembros reportados no debe romper ni inventar roles.
func TestBuildGroupInfoResponseToleratesEmptyGroup(t *testing.T) {
	info := &types.GroupInfo{JID: jid(t, "120363000000000001@g.us")}

	resp := buildGroupInfoResponse(info, types.JID{}, "", identityCanonicalizer)
	if len(resp.GetParticipants()) != 0 {
		t.Fatalf("se esperaban cero participantes: %+v", resp.GetParticipants())
	}
	if resp.GetSelfRole() != "unknown" {
		t.Fatalf("sin usuario propio el rol debía ser unknown, obtenido %q", resp.GetSelfRole())
	}
}

// Sin conexión el RPC responde un error de estado en lugar de una respuesta vacía.
func TestGetGroupInfoRequiresConnection(t *testing.T) {
	plugin := NewWhatsAppPlugin()

	_, err := plugin.GetGroupInfo(context.Background(), &conduitv1.PluginGetGroupInfoRequest{ChatId: "120363000000000000@g.us"})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("se esperaba FailedPrecondition, obtenido %v", err)
	}
}

// El manifest declara la capacidad que habilita el panel de grupo en el core.
func TestManifestDeclaresGroupInfoCapability(t *testing.T) {
	manifest, err := NewWhatsAppPlugin().GetManifest(context.Background(), &conduitv1.GetManifestRequest{})
	if err != nil {
		t.Fatalf("GetManifest: %v", err)
	}
	for _, capability := range manifest.GetCapabilities() {
		if capability == "group_info" {
			return
		}
	}
	t.Fatalf("el manifest no declara group_info: %v", manifest.GetCapabilities())
}
