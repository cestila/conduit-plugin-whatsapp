package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	conduitv1 "github.com/cestila/ConduitOmniChat/sdk/conduitv1"
	"go.mau.fi/whatsmeow/types"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	_ "modernc.org/sqlite"
)

// openPollDB abre SQLite y crea la tabla persistente conduit_wa_polls sin tomar p.mu.
func openPollDB(ctx context.Context, dbPath string) (*sql.DB, error) {
	dsn := fmt.Sprintf("file:%s?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)", dbPath)
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS conduit_wa_polls (
			msg_id TEXT PRIMARY KEY,
			chat_jid TEXT NOT NULL DEFAULT '',
			sender_jid TEXT NOT NULL DEFAULT '',
			question TEXT NOT NULL,
			option_names TEXT NOT NULL,
			selectable INTEGER NOT NULL DEFAULT 1,
			votes TEXT NOT NULL DEFAULT '{}',
			is_closed INTEGER NOT NULL DEFAULT 0,
			updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);`); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

// ensurePollStore abre la tabla persistente conduit_wa_polls dentro de la base
// de sesión de WhatsApp. Las encuestas sobreviven así a los reinicios: sin eso
// pollCache (memoria) se perdía y votar/descifrar votos fallaba tras reiniciar.
func (p *WhatsAppPlugin) ensurePollStore(ctx context.Context, dbPath string) error {
	db, err := openPollDB(ctx, dbPath)
	if err != nil {
		return err
	}
	p.mu.Lock()
	old := p.pollDB
	p.pollDB = db
	p.mu.Unlock()
	if old != nil {
		_ = old.Close()
	}
	return nil
}

// ensurePollStoreLocked es la variante para llamadores que ya sostienen p.mu.Lock().
func (p *WhatsAppPlugin) ensurePollStoreLocked(ctx context.Context, dbPath string) error {
	db, err := openPollDB(ctx, dbPath)
	if err != nil {
		return err
	}
	old := p.pollDB
	p.pollDB = db
	if old != nil {
		_ = old.Close()
	}
	return nil
}

func (p *WhatsAppPlugin) pollStore() *sql.DB {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.pollDB
}

// rememberPollMeta registra la encuesta en memoria y la persiste en la base de sesión.
func (p *WhatsAppPlugin) rememberPollMeta(msgID string, senderJID types.JID, pollProto *conduitv1.ProtoPoll) {
	if msgID == "" || pollProto == nil {
		return
	}
	meta := metaFromProto(senderJID, pollProto)
	p.pollCache.Store(msgID, meta)
	p.persistPollMeta(msgID, meta)
}

func metaFromProto(senderJID types.JID, pollProto *conduitv1.ProtoPoll) *whatsAppPollMeta {
	var optionNames []string
	for _, opt := range pollProto.Options {
		optionNames = append(optionNames, opt.Text)
	}
	return &whatsAppPollMeta{
		SenderJID:   senderJID,
		Question:    pollProto.Question,
		OptionNames: optionNames,
		Selectable:  pollProto.SelectableCount,
		UserVotes:   make(map[string][]string),
	}
}

// persistPollMeta guarda el estado completo de la encuesta (upsert).
func (p *WhatsAppPlugin) persistPollMeta(msgID string, meta *whatsAppPollMeta) {
	db := p.pollStore()
	if db == nil || msgID == "" || meta == nil {
		return
	}
	meta.mu.Lock()
	optionsJSON, _ := json.Marshal(meta.OptionNames)
	votes := meta.UserVotes
	if votes == nil {
		votes = map[string][]string{}
	}
	votesJSON, _ := json.Marshal(votes)
	question := meta.Question
	selectable := meta.Selectable
	sender := meta.SenderJID.String()
	meta.mu.Unlock()
	_, _ = db.ExecContext(context.Background(), `
		INSERT INTO conduit_wa_polls (msg_id, sender_jid, question, option_names, selectable, votes, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, CURRENT_TIMESTAMP)
		ON CONFLICT(msg_id) DO UPDATE SET
			sender_jid=excluded.sender_jid, question=excluded.question,
			option_names=excluded.option_names, selectable=excluded.selectable,
			votes=excluded.votes, updated_at=CURRENT_TIMESTAMP;`,
		msgID, sender, question, string(optionsJSON), selectable, string(votesJSON))
}

// persistPollVotes actualiza sólo los votos de una encuesta ya registrada.
func (p *WhatsAppPlugin) persistPollVotes(msgID string, meta *whatsAppPollMeta) {
	p.persistPollMeta(msgID, meta)
}

// getPollMeta devuelve los metadatos de una encuesta desde memoria o, si no
// están, desde la base de sesión (restaurados tras un reinicio).
func (p *WhatsAppPlugin) getPollMeta(msgID string) *whatsAppPollMeta {
	if msgID == "" {
		return nil
	}
	if val, ok := p.pollCache.Load(msgID); ok {
		if m, ok := val.(*whatsAppPollMeta); ok {
			return m
		}
	}
	db := p.pollStore()
	if db == nil {
		return nil
	}
	var senderStr, question, optionsJSON, votesJSON string
	var selectable int32
	err := db.QueryRowContext(context.Background(), `
		SELECT sender_jid, question, option_names, selectable, votes
		FROM conduit_wa_polls WHERE msg_id = ?;`, msgID).Scan(&senderStr, &question, &optionsJSON, &selectable, &votesJSON)
	if err != nil {
		return nil
	}
	var optionNames []string
	_ = json.Unmarshal([]byte(optionsJSON), &optionNames)
	votes := map[string][]string{}
	_ = json.Unmarshal([]byte(votesJSON), &votes)
	senderJID, _ := types.ParseJID(senderStr)
	meta := &whatsAppPollMeta{
		SenderJID:   senderJID,
		Question:    question,
		OptionNames: optionNames,
		Selectable:  selectable,
		UserVotes:   votes,
	}
	p.pollCache.Store(msgID, meta)
	return meta
}

// SendPoll crea una encuesta en WhatsApp con BuildPollCreation y la envía al chat.
func (p *WhatsAppPlugin) SendPoll(ctx context.Context, req *conduitv1.PluginSendPollRequest) (*conduitv1.PluginSendPollResponse, error) {
	p.mu.RLock()
	client := p.client
	p.mu.RUnlock()
	if client == nil || !client.IsConnected() {
		return nil, status.Error(codes.Unavailable, "el cliente de WhatsApp no está conectado")
	}
	chatJID, ok := resolveRecipientJID(req.GetRemoteChatId())
	if !ok {
		return &conduitv1.PluginSendPollResponse{Success: false, ErrorMessage: fmt.Sprintf("destinatario de WhatsApp inválido: %s", req.GetRemoteChatId())}, nil
	}
	question := strings.TrimSpace(req.GetQuestion())
	options := make([]string, 0, len(req.GetOptions()))
	for _, o := range req.GetOptions() {
		if trimmed := strings.TrimSpace(o); trimmed != "" {
			options = append(options, trimmed)
		}
	}
	if question == "" || len(options) < 2 {
		return &conduitv1.PluginSendPollResponse{Success: false, ErrorMessage: "la encuesta necesita pregunta y al menos dos opciones"}, nil
	}
	selectable := int(req.GetSelectableCount())
	if selectable <= 0 {
		selectable = 1
	}
	if selectable > len(options) {
		selectable = len(options)
	}
	pollMsg := client.BuildPollCreation(question, options, selectable)
	resp, err := client.SendMessage(ctx, chatJID, pollMsg)
	if err != nil {
		return &conduitv1.PluginSendPollResponse{Success: false, ErrorMessage: fmt.Sprintf("error enviando encuesta a WhatsApp: %v", err)}, nil
	}
	remoteID := string(resp.ID)
	protoOptions := make([]*conduitv1.ProtoPollOption, 0, len(options))
	for i, opt := range options {
		protoOptions = append(protoOptions, &conduitv1.ProtoPollOption{Id: fmt.Sprintf("%d", i), Text: opt})
	}
	pollProto := &conduitv1.ProtoPoll{
		Question:        question,
		Options:         protoOptions,
		SelectableCount: int32(selectable),
		PollId:          remoteID,
		CreatorIsMe:     true,
		AllowMultiple:   selectable > 1,
	}
	senderJID := chatJID
	if client.Store != nil && client.Store.ID != nil {
		senderJID = *client.Store.ID
	}
	p.rememberPollMeta(remoteID, senderJID, pollProto)
	return &conduitv1.PluginSendPollResponse{Success: true, RemoteMessageId: remoteID, Poll: pollProto}, nil
}

// ClosePoll: WhatsApp no expone cierre de encuestas en su protocolo.
func (p *WhatsAppPlugin) ClosePoll(ctx context.Context, req *conduitv1.PluginClosePollRequest) (*conduitv1.PluginClosePollResponse, error) {
	return &conduitv1.PluginClosePollResponse{
		Success:      false,
		ErrorMessage: "WhatsApp no permite cerrar una encuesta después de enviarla",
	}, nil
}

// GetPollVoters lista los votantes conocidos de una encuesta desde la caché
// persistente (los votos propios registrados al votar y los descifrados entrantes),
// resolviendo JIDs @lid a teléfono canónico y nombres de contacto.
func (p *WhatsAppPlugin) GetPollVoters(ctx context.Context, req *conduitv1.PluginGetPollVotersRequest) (*conduitv1.PluginGetPollVotersResponse, error) {
	meta := p.getPollMeta(req.GetRemoteMessageId())
	if meta == nil {
		return &conduitv1.PluginGetPollVotersResponse{Success: false, ErrorMessage: "encuesta desconocida: no se registró al recibirla"}, nil
	}
	optionIdx := -1
	if sel := strings.TrimSpace(req.GetOptionId()); sel != "" {
		for idx, name := range meta.OptionNames {
			if sel == name || sel == fmt.Sprintf("%d", idx) {
				optionIdx = idx
				break
			}
		}
	}
	meta.mu.Lock()
	var matched []string
	for voter, chosen := range meta.UserVotes {
		if optionIdx >= 0 && (optionIdx >= len(meta.OptionNames) || !containsString(chosen, meta.OptionNames[optionIdx])) {
			continue
		}
		matched = append(matched, voter)
	}
	meta.mu.Unlock()

	voters := make([]*conduitv1.PollVoter, 0, len(matched))
	for _, rawVoter := range matched {
		userID, displayName := p.resolvePollVoter(ctx, rawVoter)
		voters = append(voters, &conduitv1.PollVoter{UserId: userID, DisplayName: displayName, VotedAtUnix: 0})
	}
	sort.Slice(voters, func(i, j int) bool {
		li := strings.ToLower(voters[i].DisplayName)
		lj := strings.ToLower(voters[j].DisplayName)
		if li != lj {
			return li < lj
		}
		return voters[i].UserId < voters[j].UserId
	})
	return &conduitv1.PluginGetPollVotersResponse{Success: true, Voters: voters}, nil
}

// resolvePollVoter normaliza el identificador del votante (incluidos @lid) y
// busca su nombre en el store de whatsmeow o en la base de sesión SQLite.
func (p *WhatsAppPlugin) resolvePollVoter(ctx context.Context, rawVoter string) (string, string) {
	rawVoter = strings.TrimSpace(rawVoter)
	if strings.EqualFold(rawVoter, "me") {
		return "me", "me"
	}
	jid, err := types.ParseJID(rawVoter)
	if err != nil || jid.User == "" {
		return rawVoter, rawVoter
	}
	canonical := p.resolveCanonicalJID(ctx, jid)
	if canonical.Server == types.HiddenUserServer {
		if pn := p.lookupLIDPhoneInDB(ctx, canonical.User); pn != "" {
			canonical = types.NewJID(pn, types.DefaultUserServer)
		}
	}
	canonical = canonical.ToNonAD()
	userID := canonical.String()

	name := strings.TrimSpace(p.resolveContactName(ctx, canonical, ""))
	if name == "" && canonical != jid {
		name = strings.TrimSpace(p.resolveContactName(ctx, jid, ""))
	}
	if name == "" {
		name = p.lookupContactNameInDB(ctx, canonical.String())
	}
	if name == "" && canonical.String() != jid.ToNonAD().String() {
		name = p.lookupContactNameInDB(ctx, jid.ToNonAD().String())
	}
	if name == "" {
		name = canonical.User
	}
	return userID, name
}

func (p *WhatsAppPlugin) lookupLIDPhoneInDB(ctx context.Context, lid string) string {
	db := p.pollStore()
	if db == nil || lid == "" {
		return ""
	}
	var pn string
	if err := db.QueryRowContext(ctx, `SELECT pn FROM whatsmeow_lid_map WHERE lid = ? LIMIT 1;`, lid).Scan(&pn); err != nil {
		return ""
	}
	return strings.TrimSpace(pn)
}

func (p *WhatsAppPlugin) lookupContactNameInDB(ctx context.Context, jid string) string {
	db := p.pollStore()
	if db == nil || jid == "" {
		return ""
	}
	var fullName, businessName, pushName, firstName string
	if err := db.QueryRowContext(ctx, `
		SELECT coalesce(full_name,''), coalesce(business_name,''), coalesce(push_name,''), coalesce(first_name,'')
		FROM whatsmeow_contacts WHERE their_jid = ? LIMIT 1;`, jid).Scan(&fullName, &businessName, &pushName, &firstName); err != nil {
		return ""
	}
	for _, candidate := range []string{fullName, businessName, pushName, firstName} {
		if trimmed := strings.TrimSpace(candidate); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

func containsString(list []string, want string) bool {
	for _, v := range list {
		if v == want {
			return true
		}
	}
	return false
}
