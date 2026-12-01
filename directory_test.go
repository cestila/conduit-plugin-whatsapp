package main

import (
	"context"
	"fmt"
	"testing"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow"
	waAdv "go.mau.fi/whatsmeow/proto/waAdv"
	"go.mau.fi/whatsmeow/store"
	"go.mau.fi/whatsmeow/store/sqlstore"
	"go.mau.fi/whatsmeow/types"
	waLog "go.mau.fi/whatsmeow/util/log"
	_ "modernc.org/sqlite"
)

func newDirectoryTestPlugin(t *testing.T) (*WhatsAppPlugin, *store.Device) {
	t.Helper()
	ctx := context.Background()
	container, err := sqlstore.New(ctx, "sqlite", "file::memory:?_pragma=foreign_keys(1)", waLog.Noop)
	if err != nil {
		t.Fatalf("failed to create sqlstore: %v", err)
	}
	t.Cleanup(func() { _ = container.Close() })

	deviceStore := container.NewDevice()
	ownJID := types.NewJID("5491100000000", types.DefaultUserServer)
	deviceStore.ID = &ownJID
	deviceStore.AdvSecretKey = make([]byte, 32)
	deviceStore.Account = &waAdv.ADVSignedDeviceIdentity{
		Details:             []byte{1},
		AccountSignature:    make([]byte, 64),
		AccountSignatureKey: make([]byte, 32),
		DeviceSignature:     make([]byte, 64),
	}
	if err := container.PutDevice(ctx, deviceStore); err != nil {
		t.Fatalf("PutDevice: %v", err)
	}

	plugin := NewWhatsAppPlugin()
	plugin.client = whatsmeow.NewClient(deviceStore, waLog.Noop)
	return plugin, deviceStore
}

func directoryEntriesByRemote(resp *conduitv1.PluginSearchDirectoryResponse) map[string]*conduitv1.PluginDirectoryEntry {
	entries := make(map[string]*conduitv1.PluginDirectoryEntry, len(resp.GetEntries()))
	for _, entry := range resp.GetEntries() {
		entries[entry.GetRemoteId()] = entry
	}
	return entries
}

func TestSearchDirectoryMatchesNamesPhoneAndJIDCaseInsensitively(t *testing.T) {
	ctx := context.Background()
	plugin, deviceStore := newDirectoryTestPlugin(t)

	aliceJID := types.NewJID("5491155550001", types.DefaultUserServer)
	bobJID := types.NewJID("5491155550002", types.DefaultUserServer)
	carolJID := types.NewJID("5491155550003", types.DefaultUserServer)
	if err := deviceStore.Contacts.PutContactName(ctx, aliceJID, "Alice Wonderland", "Alice"); err != nil {
		t.Fatalf("PutContactName Alice: %v", err)
	}
	if _, _, err := deviceStore.Contacts.PutPushName(ctx, bobJID, "Beto Constructor"); err != nil {
		t.Fatalf("PutPushName Bob: %v", err)
	}
	if _, _, err := deviceStore.Contacts.PutBusinessName(ctx, carolJID, "Carol Café"); err != nil {
		t.Fatalf("PutBusinessName Carol: %v", err)
	}

	tests := []struct {
		name    string
		query   string
		wantJID string
	}{
		{name: "nombre completo", query: "ALICE", wantJID: aliceJID.String()},
		{name: "push name", query: "beto", wantJID: bobJID.String()},
		{name: "nombre de negocio", query: "café", wantJID: carolJID.String()},
		{name: "teléfono parcial", query: "55550002", wantJID: bobJID.String()},
		{name: "jid", query: "5491155550001", wantJID: aliceJID.String()},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			resp, err := plugin.SearchDirectory(ctx, &conduitv1.PluginSearchDirectoryRequest{
				AccountId: "wa-acc-1",
				Query:     tt.query,
				Limit:     10,
			})
			if err != nil {
				t.Fatalf("SearchDirectory devolvió error: %v", err)
			}
			if resp.GetErrorMessage() != "" {
				t.Fatalf("error_message inesperado: %s", resp.GetErrorMessage())
			}
			if len(resp.GetEntries()) != 1 {
				t.Fatalf("se esperaba un resultado para %q, obtenidos %d: %+v", tt.query, len(resp.GetEntries()), resp.GetEntries())
			}
			entry := resp.GetEntries()[0]
			if entry.GetRemoteId() != tt.wantJID {
				t.Fatalf("remote_id = %q, esperado %q", entry.GetRemoteId(), tt.wantJID)
			}
			if !entry.GetIsKnownContact() {
				t.Fatalf("el contacto del store debía marcarse is_known_contact: %+v", entry)
			}
		})
	}
}

func TestSearchDirectoryHonoursLimit(t *testing.T) {
	ctx := context.Background()
	plugin, deviceStore := newDirectoryTestPlugin(t)

	for i := 0; i < 5; i++ {
		contactJID := types.NewJID(fmt.Sprintf("549117777%04d", i), types.DefaultUserServer)
		if err := deviceStore.Contacts.PutContactName(ctx, contactJID, fmt.Sprintf("Contacto %02d", i), ""); err != nil {
			t.Fatalf("PutContactName %d: %v", i, err)
		}
	}

	resp, err := plugin.SearchDirectory(ctx, &conduitv1.PluginSearchDirectoryRequest{
		AccountId: "wa-acc-1",
		Query:     "contacto",
		Limit:     2,
	})
	if err != nil {
		t.Fatalf("SearchDirectory devolvió error: %v", err)
	}
	if len(resp.GetEntries()) != 2 {
		t.Fatalf("limit=2 debía devolver 2 entradas, obtenidas %d", len(resp.GetEntries()))
	}
}

func TestSearchDirectoryEmptyQueryUsesDefaultBound(t *testing.T) {
	ctx := context.Background()
	plugin, deviceStore := newDirectoryTestPlugin(t)

	total := defaultDirectorySearchLimit + 5
	for i := 0; i < total; i++ {
		contactJID := types.NewJID(fmt.Sprintf("549118888%04d", i), types.DefaultUserServer)
		if err := deviceStore.Contacts.PutContactName(ctx, contactJID, fmt.Sprintf("Contacto %03d", i), ""); err != nil {
			t.Fatalf("PutContactName %d: %v", i, err)
		}
	}

	for _, query := range []string{"", "   "} {
		resp, err := plugin.SearchDirectory(ctx, &conduitv1.PluginSearchDirectoryRequest{
			AccountId: "wa-acc-1",
			Query:     query,
			Limit:     0,
		})
		if err != nil {
			t.Fatalf("SearchDirectory devolvió error: %v", err)
		}
		if got := len(resp.GetEntries()); got != defaultDirectorySearchLimit {
			t.Fatalf("query %q debía devolver el tope por defecto %d, obtuvo %d", query, defaultDirectorySearchLimit, got)
		}
	}
}

func TestSearchDirectoryWithoutStoreReportsErrorWithoutFailing(t *testing.T) {
	plugin := NewWhatsAppPlugin()

	resp, err := plugin.SearchDirectory(context.Background(), &conduitv1.PluginSearchDirectoryRequest{
		AccountId: "wa-acc-1",
		Query:     "alice",
	})
	if err != nil {
		t.Fatalf("SearchDirectory no debía fallar sin store: %v", err)
	}
	if resp.GetErrorMessage() == "" {
		t.Fatalf("se esperaba un error_message cuando falta el store: %+v", resp)
	}
	if len(resp.GetEntries()) != 0 {
		t.Fatalf("sin store no debía haber entradas: %+v", resp.GetEntries())
	}
}
