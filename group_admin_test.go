package main

import (
	"context"
	"strings"
	"testing"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"github.com/cestila/ConduitOmniChat/sdk/pluginsdk"
	"go.mau.fi/whatsmeow"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type fakeGroupAdminUpdate struct {
	group        types.JID
	participants []types.JID
	action       whatsmeow.ParticipantChange
}

type fakeGroupAdminClient struct {
	connected bool
	info      *types.GroupInfo
	infoErr   error
	updateErr error
	leaveErr  error

	updates      []fakeGroupAdminUpdate
	leaves       []types.JID
	getInfoCalls int
}

func (f *fakeGroupAdminClient) IsConnected() bool { return f.connected }

func (f *fakeGroupAdminClient) GetGroupInfo(context.Context, types.JID) (*types.GroupInfo, error) {
	f.getInfoCalls++
	if f.infoErr != nil {
		return nil, f.infoErr
	}
	return f.info, nil
}

func (f *fakeGroupAdminClient) UpdateGroupParticipants(_ context.Context, group types.JID, participants []types.JID, action whatsmeow.ParticipantChange) ([]types.GroupParticipant, error) {
	f.updates = append(f.updates, fakeGroupAdminUpdate{
		group:        group,
		participants: append([]types.JID(nil), participants...),
		action:       action,
	})
	if f.updateErr != nil {
		return nil, f.updateErr
	}
	return nil, nil
}

func (f *fakeGroupAdminClient) LeaveGroup(_ context.Context, group types.JID) error {
	f.leaves = append(f.leaves, group)
	return f.leaveErr
}

func newGroupAdminPlugin(t *testing.T, fake *fakeGroupAdminClient) *WhatsAppPlugin {
	t.Helper()
	plugin := NewWhatsAppPlugin()
	plugin.groupAdminOps = fake
	return plugin
}

func TestGroupAdminMapsOperationsToWhatsmeow(t *testing.T) {
	groupJID := "120363000000000001@g.us"
	targetJID := "5491100000001@s.whatsapp.net"

	tests := []struct {
		name   string
		op     conduitv1.GroupAdminOp
		action whatsmeow.ParticipantChange
	}{
		{name: "agregar", op: conduitv1.GroupAdminOp_GROUP_ADMIN_OP_ADD, action: whatsmeow.ParticipantChangeAdd},
		{name: "quitar", op: conduitv1.GroupAdminOp_GROUP_ADMIN_OP_REMOVE, action: whatsmeow.ParticipantChangeRemove},
		{name: "promover", op: conduitv1.GroupAdminOp_GROUP_ADMIN_OP_PROMOTE, action: whatsmeow.ParticipantChangePromote},
		{name: "degradar", op: conduitv1.GroupAdminOp_GROUP_ADMIN_OP_DEMOTE, action: whatsmeow.ParticipantChangeDemote},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fake := &fakeGroupAdminClient{
				connected: true,
				info: &types.GroupInfo{
					GroupName:  types.GroupName{Name: "Familia"},
					GroupTopic: types.GroupTopic{Topic: "Los sábados hay asado"},
					Participants: []types.GroupParticipant{
						{JID: jid(t, targetJID), IsAdmin: true},
					},
				},
			}
			plugin := newGroupAdminPlugin(t, fake)

			resp, err := plugin.GroupAdmin(context.Background(), &conduitv1.PluginGroupAdminRequest{
				AccountId: "wa-acc-1",
				ChatId:    groupJID,
				Op:        tt.op,
				RemoteId:  targetJID,
			})
			if err != nil {
				t.Fatalf("GroupAdmin devolvió error: %v", err)
			}
			if !resp.GetSuccess() {
				t.Fatalf("se esperaba success=true: %+v", resp)
			}
			if len(fake.updates) != 1 {
				t.Fatalf("se esperaba una llamada a UpdateGroupParticipants, obtenidas %d", len(fake.updates))
			}
			update := fake.updates[0]
			if update.group.String() != groupJID {
				t.Fatalf("grupo actualizado = %s, esperado %s", update.group, groupJID)
			}
			if update.action != tt.action {
				t.Fatalf("acción = %q, esperada %q", update.action, tt.action)
			}
			if len(update.participants) != 1 || update.participants[0].String() != targetJID {
				t.Fatalf("participantes actualizados = %v, esperado [%s]", update.participants, targetJID)
			}
			if fake.getInfoCalls != 1 {
				t.Fatalf("se esperaba un refresco con GetGroupInfo, obtenidos %d", fake.getInfoCalls)
			}
			if fake.info != nil && (resp.GetTitle() != "Familia" || resp.GetDescription() != "Los sábados hay asado") {
				t.Fatalf("snapshot no refrescado: %+v", resp)
			}
			if len(resp.GetParticipants()) != 1 || resp.GetParticipants()[0].GetRemoteId() != targetJID {
				t.Fatalf("participantes del snapshot inesperados: %+v", resp.GetParticipants())
			}
			if resp.GetParticipants()[0].GetRole() != "admin" {
				t.Fatalf("rol del snapshot = %q, esperado admin", resp.GetParticipants()[0].GetRole())
			}
		})
	}
}

func TestGroupAdminLeaveReturnsEmptySnapshot(t *testing.T) {
	groupJID := "120363000000000002@g.us"
	fake := &fakeGroupAdminClient{
		connected: true,
		info: &types.GroupInfo{
			GroupName: types.GroupName{Name: "Familia"},
			Participants: []types.GroupParticipant{
				{JID: jid(t, "5491100000001@s.whatsapp.net")},
			},
		},
	}
	plugin := newGroupAdminPlugin(t, fake)

	resp, err := plugin.GroupAdmin(context.Background(), &conduitv1.PluginGroupAdminRequest{
		ChatId:   groupJID,
		Op:       conduitv1.GroupAdminOp_GROUP_ADMIN_OP_LEAVE,
		RemoteId: "ignorado@s.whatsapp.net",
	})
	if err != nil {
		t.Fatalf("GroupAdmin(LEAVE) devolvió error: %v", err)
	}
	if !resp.GetSuccess() {
		t.Fatalf("se esperaba success=true: %+v", resp)
	}
	if len(fake.leaves) != 1 || fake.leaves[0].String() != groupJID {
		t.Fatalf("LeaveGroup no se llamó con el grupo correcto: %v", fake.leaves)
	}
	if len(fake.updates) != 0 {
		t.Fatalf("LEAVE no debía actualizar participantes: %v", fake.updates)
	}
	if fake.getInfoCalls != 0 {
		t.Fatalf("LEAVE no debía pedir el grupo después de salir, llamadas=%d", fake.getInfoCalls)
	}
	if len(resp.GetParticipants()) != 0 {
		t.Fatalf("LEAVE debía devolver participantes vacíos: %+v", resp.GetParticipants())
	}
	if resp.GetSelfRole() != "" {
		t.Fatalf("LEAVE debía devolver self_role vacío, obtenido %q", resp.GetSelfRole())
	}
}

func TestGroupAdminProviderRejectionReportsReason(t *testing.T) {
	tests := []struct {
		name string
		op   conduitv1.GroupAdminOp
		fake *fakeGroupAdminClient
	}{
		{
			name: "actualizar participantes",
			op:   conduitv1.GroupAdminOp_GROUP_ADMIN_OP_ADD,
			fake: &fakeGroupAdminClient{connected: true, updateErr: errTestProviderRejected},
		},
		{
			name: "salir",
			op:   conduitv1.GroupAdminOp_GROUP_ADMIN_OP_LEAVE,
			fake: &fakeGroupAdminClient{connected: true, leaveErr: errTestProviderRejected},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plugin := newGroupAdminPlugin(t, tt.fake)
			resp, err := plugin.GroupAdmin(context.Background(), &conduitv1.PluginGroupAdminRequest{
				ChatId:   "120363000000000003@g.us",
				Op:       tt.op,
				RemoteId: "5491100000001@s.whatsapp.net",
			})
			if err != nil {
				t.Fatalf("un rechazo del proveedor no debía ser un error gRPC: %v", err)
			}
			if resp.GetSuccess() {
				t.Fatalf("se esperaba success=false: %+v", resp)
			}
			if strings.TrimSpace(resp.GetErrorMessage()) == "" {
				t.Fatalf("se esperaba un error_message legible: %+v", resp)
			}
		})
	}
}

func TestGroupAdminRequiresConnection(t *testing.T) {
	plugin := NewWhatsAppPlugin()
	_, err := plugin.GroupAdmin(context.Background(), &conduitv1.PluginGroupAdminRequest{
		ChatId:   "120363000000000004@g.us",
		Op:       conduitv1.GroupAdminOp_GROUP_ADMIN_OP_LEAVE,
		RemoteId: "",
	})
	if status.Code(err) != codes.FailedPrecondition {
		t.Fatalf("se esperaba FailedPrecondition sin conexión, obtenido %v", err)
	}

	plugin = newGroupAdminPlugin(t, &fakeGroupAdminClient{connected: false})
	_, err = plugin.GroupAdmin(context.Background(), &conduitv1.PluginGroupAdminRequest{
		ChatId: "120363000000000004@g.us",
		Op:     conduitv1.GroupAdminOp_GROUP_ADMIN_OP_LEAVE,
	})
	if status.Code(err) != codes.Unavailable {
		t.Fatalf("se esperaba Unavailable desconectado, obtenido %v", err)
	}
}

// El manifest declara las capacidades que habilitan las acciones y el directorio en el core.
func TestManifestDeclaresGroupAdminCapabilities(t *testing.T) {
	manifest, err := NewWhatsAppPlugin().GetManifest(context.Background(), &conduitv1.GetManifestRequest{})
	if err != nil {
		t.Fatalf("GetManifest: %v", err)
	}
	capabilities := make(map[string]bool, len(manifest.GetCapabilities()))
	for _, capability := range manifest.GetCapabilities() {
		capabilities[capability] = true
	}
	for _, required := range []string{pluginsdk.CapabilityGroupAdmin, pluginsdk.CapabilityContactDirectory} {
		if !capabilities[required] {
			t.Fatalf("el manifest no declara %s: %v", required, manifest.GetCapabilities())
		}
	}
}

type providerRejectedError struct{}

func (providerRejectedError) Error() string { return "no sos administrador de este grupo" }

var errTestProviderRejected = providerRejectedError{}
