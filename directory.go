package main

import (
	"context"
	"fmt"
	"sort"
	"strings"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow/types"
)

// defaultDirectorySearchLimit es el tope que se aplica cuando el cliente no fija uno,
// para que una consulta vacía no devuelva el store completo.
const defaultDirectorySearchLimit = 50

// SearchDirectory busca en el store local de contactos de whatsmeow. No hace una
// consulta de red por tecla: filtra los contactos ya sincronizados por nombre, teléfono
// o JID, sin distinguir mayúsculas, y respeta el límite pedido.
func (p *WhatsAppPlugin) SearchDirectory(ctx context.Context, req *conduitv1.PluginSearchDirectoryRequest) (*conduitv1.PluginSearchDirectoryResponse, error) {
	p.mu.RLock()
	client := p.client
	p.mu.RUnlock()

	if client == nil || client.Store == nil || client.Store.Contacts == nil {
		return &conduitv1.PluginSearchDirectoryResponse{
			ErrorMessage: "whatsapp store not initialized",
		}, nil
	}

	contacts, err := client.Store.Contacts.GetAllContacts(ctx)
	if err != nil {
		return &conduitv1.PluginSearchDirectoryResponse{
			ErrorMessage: fmt.Sprintf("failed to load contacts: %v", err),
		}, nil
	}

	query := strings.ToLower(strings.TrimSpace(req.GetQuery()))
	limit := int(req.GetLimit())
	if limit <= 0 {
		limit = defaultDirectorySearchLimit
	}

	jids := make([]types.JID, 0, len(contacts))
	for contactJID := range contacts {
		jids = append(jids, contactJID)
	}
	// Los JID canónicos van primero para que un contacto LID y su número no dupliquen
	// la entrada y se prefiera el nombre guardado en el JID canónico.
	sort.Slice(jids, func(i, j int) bool {
		iCanonical := jids[i].Server == types.DefaultUserServer
		jCanonical := jids[j].Server == types.DefaultUserServer
		if iCanonical != jCanonical {
			return iCanonical
		}
		return jids[i].String() < jids[j].String()
	})

	byRemoteID := make(map[string]*conduitv1.PluginDirectoryEntry, len(contacts))
	for _, contactJID := range jids {
		if contactJID.Server != types.DefaultUserServer && contactJID.Server != types.HiddenUserServer {
			continue
		}
		if contactJID.User == "" || contactJID.User == "status" {
			continue
		}

		targetJID := p.resolveCanonicalJID(ctx, contactJID)
		if targetJID.Server != types.DefaultUserServer && targetJID.Server != types.HiddenUserServer {
			continue
		}
		if targetJID.User == "" || targetJID.User == "status" {
			continue
		}

		contact := contacts[contactJID]
		displayName := directoryDisplayName(contact)
		if !directoryContactMatches(query, contact, contactJID, targetJID) {
			continue
		}

		remoteID := targetJID.String()
		if existing, ok := byRemoteID[remoteID]; ok && existing.GetDisplayName() != "" {
			continue
		}

		entry := &conduitv1.PluginDirectoryEntry{
			RemoteId:       remoteID,
			DisplayName:    displayName,
			Phone:          phoneFromCanonicalJID(targetJID),
			Handle:         targetJID.User,
			IsKnownContact: true,
		}
		if displayName == "" {
			entry.DisplayName = entry.GetPhone()
			if entry.DisplayName == "" {
				entry.DisplayName = entry.GetHandle()
			}
		}
		if cached, ok := p.avatarCache.Load(remoteID); ok {
			if avatarURL, ok := cached.(string); ok {
				entry.AvatarUrl = avatarURL
			}
		}
		byRemoteID[remoteID] = entry
	}

	entries := make([]*conduitv1.PluginDirectoryEntry, 0, len(byRemoteID))
	for _, entry := range byRemoteID {
		entries = append(entries, entry)
	}
	sort.Slice(entries, func(i, j int) bool {
		iName := strings.ToLower(entries[i].GetDisplayName())
		jName := strings.ToLower(entries[j].GetDisplayName())
		if iName != jName {
			return iName < jName
		}
		return entries[i].GetRemoteId() < entries[j].GetRemoteId()
	})
	if len(entries) > limit {
		entries = entries[:limit]
	}

	return &conduitv1.PluginSearchDirectoryResponse{Entries: entries}, nil
}

func directoryDisplayName(contact types.ContactInfo) string {
	for _, name := range []string{contact.FullName, contact.BusinessName, contact.PushName, contact.FirstName} {
		if name != "" {
			return name
		}
	}
	return ""
}

func directoryContactMatches(query string, contact types.ContactInfo, contactJID, targetJID types.JID) bool {
	if query == "" {
		return true
	}
	candidates := []string{
		contact.PushName,
		contact.FullName,
		contact.BusinessName,
		contact.FirstName,
		phoneFromCanonicalJID(targetJID),
		targetJID.String(),
		contactJID.String(),
	}
	for _, candidate := range candidates {
		if candidate != "" && strings.Contains(strings.ToLower(candidate), query) {
			return true
		}
	}
	return false
}
