package services

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"cogitor-iot-platform/internal/auth"
	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/db"
	"cogitor-iot-platform/internal/metrics"
	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/plugins"
	"cogitor-iot-platform/internal/protocol"
)

var idRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}$`)

type Publisher interface {
	Publish(topic string, qos byte, retained bool, payload []byte) error
	Connected() bool
}

// DevicePublisher delivers a packet only to the sessions of one MQTT username
// or of one device. Short-style downlink topics (v1/me/...) and ThingsBoard
// topics (v1/devices/me/...) are shared by every device, so they must never be
// published to the topic tree.
type DevicePublisher interface {
	PublishToUser(username, topic string, qos byte, payload []byte) error
	PublishToDevice(devicePK int64, topic string, qos byte, payload []byte) error
}

// MQTTSession drops live broker sessions and exposes connection status.
type MQTTSession interface {
	DropDevice(devicePK int64)
	Status() models.MQTTStatus
}

// DownlinkSink receives server-to-device downlinks for non-MQTT transports
// (such as CoAP Observe + polling).
type DownlinkSink interface {
	DeliverDownlink(d *models.Device, capability, operation string, payload []byte) bool
	DropDevice(devicePK int64)
	Status() models.CoAPStatus
}

// Hub delivers dashboard events. accountID 0 means platform-wide (platform admin only).
type Hub interface {
	Broadcast(accountID int64, event string, data any)
}

type Platform struct {
	DB   *db.DB
	Cfg  config.Config
	MQTT MQTTSession
	CoAP DownlinkSink
	Pub  Publisher
	Hub  Hub
	Log  *slog.Logger

	mu         sync.RWMutex
	byClientID map[string]*models.Device // product.device
	byToken    map[string]*models.Device // hash -> device
	rpcWaiters map[string]chan models.RPCCall
	rpcSeq     uint32

	Plugins         *PluginHub
	ExternalPlugins *ExternalPluginHub
}

func New(database *db.DB, cfg config.Config, log *slog.Logger) *Platform {
	p := &Platform{
		DB:         database,
		Cfg:        cfg,
		Log:        log,
		byClientID: map[string]*models.Device{},
		byToken:    map[string]*models.Device{},
		rpcWaiters: map[string]chan models.RPCCall{},
	}
	p.Plugins = newPluginHub(p)
	p.ExternalPlugins = newExternalPluginHub(p)
	plugins.SetDefaultTZ(cfg.TimezoneOrUTC())
	return p
}

func (p *Platform) SetPublisher(pub Publisher)   { p.Pub = pub }
func (p *Platform) SetMQTTSession(s MQTTSession) { p.MQTT = s }
func (p *Platform) SetHub(h Hub)                 { p.Hub = h }

func (p *Platform) CoAPStatus() models.CoAPStatus {
	if p.CoAP == nil {
		return models.CoAPStatus{Clients: []models.CoAPClient{}, Events: []models.CoAPEvent{}}
	}
	return p.CoAP.Status()
}

const deviceSelect = `SELECT d.id, d.product_pk, pr.product_id, d.device_id, d.name, d.description, d.tags,
	       d.access_token_hash, d.token_prefix, d.status, d.last_seen_at, d.last_ip, d.fw_version,
	       d.topic_style, d.alink_secret, COALESCE(d.auto_ota,1),
	       COALESCE((SELECT value_json FROM device_attributes_desired WHERE device_pk = d.id AND key = 'logsEnabled'), 'false'),
	       COALESCE((SELECT value_json FROM device_attributes_desired WHERE device_pk = d.id AND key = 'logLevel'), ''),
	       d.enabled, COALESCE(pr.account_id,0), COALESCE(a.slug,''),
	       d.created_at, d.updated_at
	FROM devices d JOIN products pr ON pr.id = d.product_pk LEFT JOIN accounts a ON a.id = pr.account_id`

func (p *Platform) ReloadDeviceMaps() error {
	rows, err := p.DB.Query(deviceSelect + ` WHERE d.enabled = 1 AND (d.access_token_hash IS NOT NULL
		OR (d.topic_style='alink' AND d.alink_secret IS NOT NULL AND d.alink_secret != ''))`)
	if err != nil {
		return err
	}
	defer rows.Close()
	byClient := map[string]*models.Device{}
	byToken := map[string]*models.Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return err
		}
		for _, u := range protocol.DialectFor(d.TopicStyle).Usernames(d) {
			byClient[u] = d
		}
		if d.AccessTokenHash != "" {
			byToken[d.AccessTokenHash] = d
		}
	}
	p.mu.Lock()
	p.byClientID = byClient
	p.byToken = byToken
	p.mu.Unlock()
	return nil
}

func (p *Platform) ResolveByClientID(clientID string) *models.Device {
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.byClientID[clientID]
}

func (p *Platform) ResolveByToken(token string) *models.Device {
	h := auth.HashToken(token)
	p.mu.RLock()
	defer p.mu.RUnlock()
	return p.byToken[h]
}

func (p *Platform) emit(accountID int64, event string, data any) {
	if p.Hub != nil {
		p.Hub.Broadcast(accountID, event, data)
	}
}

// AccountIDForMQTTUser maps a broker username (device or external plugin) to its account; 0 if unknown.
func (p *Platform) AccountIDForMQTTUser(username string) int64 {
	if username == "" {
		return 0
	}
	if rest, ok := strings.CutPrefix(username, "extplg_"); ok {
		slug, _, found := strings.Cut(rest, "_")
		if !found || slug == "" {
			return 0
		}
		var id int64
		_ = p.DB.QueryRow(`SELECT id FROM accounts WHERE slug=?`, slug).Scan(&id)
		return id
	}
	if d := p.ResolveByClientID(username); d != nil {
		return d.AccountID
	}
	if d := p.ResolveByToken(username); d != nil {
		return d.AccountID
	}
	return 0
}

func (p *Platform) publishRules(accountSlug, productID, deviceID, kind string, payload any) {
	if p.Plugins != nil {
		p.Plugins.Dispatch(productID, deviceID, kind, payload)
	}
	if p.Pub == nil || !p.Cfg.Rules.Enabled {
		if p.Log != nil {
			p.Log.Warn("rules bus skipped",
				"kind", kind, "account", accountSlug,
				"product", productID, "device", deviceID,
				"pub_nil", p.Pub == nil, "enabled", p.Cfg.Rules.Enabled)
		}
		return
	}
	b, err := json.Marshal(payload)
	if err != nil {
		if p.Log != nil {
			p.Log.Warn("rules bus marshal",
				"kind", kind, "account", accountSlug,
				"product", productID, "device", deviceID,
				"error", err)
		}
		return
	}
	topic := fmt.Sprintf("%s/events/%s/%s/%s/%s", p.Cfg.Rules.Prefix, accountSlug, productID, deviceID, kind)
	if p.Log != nil {
		p.Log.Info("rules bus publish",
			"topic", topic, "kind", kind,
			"account", accountSlug, "product", productID, "device", deviceID,
			"bytes", len(b))
	}
	if err := p.Pub.Publish(topic, 0, false, b); err != nil {
		if p.Log != nil {
			p.Log.Warn("rules bus publish error",
				"topic", topic, "kind", kind,
				"account", accountSlug, "product", productID, "device", deviceID,
				"error", err)
		}
	}
	metrics.EventBusPublished(accountSlug, kind)
}

// ObserveTopicStyle stores the MQTT dialect inferred from Will / subscribe / publish prefixes.
func (p *Platform) ObserveTopicStyle(d *models.Device, style string) {
	if d == nil || !protocol.ValidStyle(style) {
		return
	}
	if d.TopicStyle == style {
		return
	}
	// Pinned dialects are provisioned, not detected: the style carries the
	// credential model (e.g. an HMAC secret instead of a token hash), so a
	// foreign-dialect Will or filter must not auto-flip the device into a
	// style it can no longer authenticate in — in either direction.
	if protocol.DialectFor(d.TopicStyle).Pinned() || protocol.DialectFor(style).Pinned() {
		return
	}
	now := db.NowMS()
	if _, err := p.DB.Exec(`UPDATE devices SET topic_style=?, updated_at=? WHERE id=?`, style, now, d.ID); err != nil && p.Log != nil {
		p.Log.Warn("failed to update device topic style", "device_id", d.ID, "err", err)
	}
	d.TopicStyle = style
	if p.Log != nil {
		p.Log.Info("topic style detected", "product", d.ProductID, "device", d.DeviceID, "style", style)
	}
	p.emit(d.AccountID, "mqtt", map[string]any{
		"product_id": d.ProductID, "device_id": d.DeviceID, "topic_style": style,
	})
}

// publishDown sends a downlink to exactly one device (QoS 1, not retained).
func (p *Platform) publishDown(d *models.Device, capability, operation string, payload []byte) error {
	coapDelivered := false
	if p.CoAP != nil {
		coapDelivered = p.CoAP.DeliverDownlink(d, capability, operation, payload)
	}
	if p.Pub == nil {
		if coapDelivered {
			return nil
		}
		return errors.New("mqtt publisher not ready")
	}
	dl := protocol.DialectFor(d.TopicStyle)
	topic, body, err := dl.Downlink(d, capability, operation, strconv.FormatInt(db.NowMS(), 10), payload)
	if err != nil {
		return err
	}
	if dl.DownViaDevice(d) {
		dp, ok := p.Pub.(DevicePublisher)
		if !ok {
			return errors.New("publisher cannot address a single device")
		}
		return dp.PublishToDevice(d.ID, topic, 1, body)
	}
	if target := dl.DownTarget(d); target != "" {
		dp, ok := p.Pub.(DevicePublisher)
		if !ok {
			return errors.New("publisher cannot address a single device")
		}
		return dp.PublishToUser(target, topic, 1, body)
	}
	return p.Pub.Publish(topic, 1, false, body)
}

func ValidateIDs(productID, deviceID string) error {
	productID = strings.TrimSpace(productID)
	deviceID = strings.TrimSpace(deviceID)
	if !idRe.MatchString(productID) {
		return errors.New("invalid product_id: use [a-zA-Z0-9][a-zA-Z0-9._-]{0,62}")
	}
	if !idRe.MatchString(deviceID) {
		return errors.New("invalid device_id: use [a-zA-Z0-9][a-zA-Z0-9._-]{0,62}")
	}
	return nil
}

func fingerprint(payload []byte) string {
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:16])
}

func (p *Platform) SeenRecently(accountID, devicePK int64, capability string, payload []byte, window time.Duration) bool {
	fp := fingerprint(payload)
	now := db.NowMS()
	var seenAt int64
	err := p.DB.QueryRow(`SELECT seen_at FROM ingest_dedup WHERE device_pk=? AND capability=? AND fingerprint=?`,
		devicePK, capability, fp).Scan(&seenAt)
	if err == nil && now-seenAt < window.Milliseconds() {
		return true
	}
	if _, err := p.DB.Exec(`INSERT INTO ingest_dedup(device_pk, account_id, capability, fingerprint, seen_at) VALUES(?,?,?,?,?)
		ON CONFLICT(device_pk, capability, fingerprint) DO UPDATE SET seen_at=excluded.seen_at`,
		devicePK, accountID, capability, fp, now); err != nil && p.Log != nil {
		p.Log.Warn("failed to upsert ingest dedup", "device_pk", devicePK, "err", err)
	}
	return false
}

func (p *Platform) Audit(accountID int64, userID *int64, actorKind, action, entityType, entityID string, detail any) {
	var dj *string
	if detail != nil {
		b, _ := json.Marshal(detail)
		s := string(b)
		dj = &s
	}
	var acc any
	if accountID > 0 {
		acc = accountID
	}
	if _, err := p.DB.Exec(`INSERT INTO audit_log(account_id, user_id, actor_kind, action, entity_type, entity_id, detail_json, created_at) VALUES(?,?,?,?,?,?,?,?)`,
		acc, userID, actorKind, action, entityType, entityID, dj, db.NowMS()); err != nil && p.Log != nil {
		p.Log.Error("failed to insert audit log", "action", action, "err", err)
	}
}

// AuditEntry is a single row from audit_log joined with user login.
type AuditEntry struct {
	ID         int64   `json:"id"`
	UserID     *int64  `json:"user_id"`
	UserLogin  string  `json:"user_login"`
	ActorKind  string  `json:"actor_kind"`
	Action     string  `json:"action"`
	EntityType string  `json:"entity_type"`
	EntityID   string  `json:"entity_id"`
	DetailJSON *string `json:"detail_json"`
	CreatedAt  int64   `json:"created_at"`
}

// ListAuditLog returns the most recent audit entries for the given account,
// optionally filtered by action and/or entity_type.
func (p *Platform) ListAuditLog(accountID int64, action, entityType string, limit int) ([]AuditEntry, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	q := `SELECT a.id, a.user_id, COALESCE(u.login,'') AS user_login, a.actor_kind, a.action, a.entity_type, a.entity_id, a.detail_json, a.created_at
		FROM audit_log a LEFT JOIN users u ON u.id = a.user_id`
	var conds []string
	var args []any
	if accountID > 0 {
		conds = append(conds, `a.account_id=?`)
		args = append(args, accountID)
	}
	if action != "" {
		conds = append(conds, `a.action=?`)
		args = append(args, action)
	}
	if entityType != "" {
		conds = append(conds, `a.entity_type=?`)
		args = append(args, entityType)
	}
	if len(conds) > 0 {
		q += ` WHERE ` + strings.Join(conds, ` AND `)
	}
	q += ` ORDER BY a.created_at DESC, a.id DESC LIMIT ?`
	args = append(args, limit)
	rows, err := p.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditEntry
	for rows.Next() {
		var e AuditEntry
		var uid sql.NullInt64
		var dj sql.NullString
		if err := rows.Scan(&e.ID, &uid, &e.UserLogin, &e.ActorKind, &e.Action, &e.EntityType, &e.EntityID, &dj, &e.CreatedAt); err != nil {
			return nil, err
		}
		if uid.Valid {
			e.UserID = &uid.Int64
		}
		if dj.Valid {
			e.DetailJSON = &dj.String
		}
		out = append(out, e)
	}
	if out == nil {
		out = []AuditEntry{}
	}
	return out, rows.Err()
}

func (p *Platform) RetentionLoop(ctx context.Context) {
	t := time.NewTicker(1 * time.Hour)
	defer t.Stop()
	for {
		p.runRetention()
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (p *Platform) runRetention() {
	days := p.Cfg.Platform.TelemetryRetentionDays
	if days <= 0 {
		return
	}
	cutoff := db.NowMS() - int64(days)*24*3600*1000
	for _, table := range []struct{ name, col string }{
		{"telemetry_samples", "ts"},
		{"events", "ts"},
		{"device_logs", "ts"},
		{"ingest_dedup", "seen_at"},
		{"attribute_history", "updated_at"},
	} {
		p.deleteInBatches(table.name, table.col, cutoff)
	}
}

func (p *Platform) deleteInBatches(table, col string, cutoff int64) {
	const batchSize = 1000
	for {
		res, err := p.DB.Exec(`DELETE FROM `+table+` WHERE id IN (SELECT id FROM `+table+` WHERE `+col+` < ? LIMIT ?)`, cutoff, batchSize)
		if err != nil {
			if p.Log != nil {
				p.Log.Warn("retention delete failed", "table", table, "err", err)
			}
			return
		}
		n, _ := res.RowsAffected()
		if n < batchSize {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func nullInt64(n sql.NullInt64) *int64 {
	if !n.Valid {
		return nil
	}
	v := n.Int64
	return &v
}

func parseTags(s string) []string {
	var tags []string
	if s == "" {
		return []string{}
	}
	_ = json.Unmarshal([]byte(s), &tags)
	if tags == nil {
		return []string{}
	}
	return tags
}

func tagsJSON(tags []string) string {
	if tags == nil {
		tags = []string{}
	}
	b, _ := json.Marshal(tags)
	return string(b)
}

func scanDevice(row interface{ Scan(dest ...any) error }) (*models.Device, error) {
	var d models.Device
	var tags string
	var tokenHash sql.NullString
	var alinkSecret sql.NullString
	var lastSeen sql.NullInt64
	var enabled, autoOTA int
	var logsEnabledJSON, logLevelJSON string
	err := row.Scan(&d.ID, &d.ProductPK, &d.ProductID, &d.DeviceID, &d.Name, &d.Description, &tags,
		&tokenHash, &d.TokenPrefix, &d.Status, &lastSeen, &d.LastIP, &d.FwVersion, &d.TopicStyle, &alinkSecret, &autoOTA, &logsEnabledJSON, &logLevelJSON, &enabled,
		&d.AccountID, &d.AccountSlug, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, err
	}
	d.Tags = parseTags(tags)
	d.AccessTokenHash = tokenHash.String
	d.AlinkSecret = alinkSecret.String
	d.LastSeenAt = nullInt64(lastSeen)
	d.AutoOTA = autoOTA == 1
	d.CollectLogs = logsEnabledJSON == "true"
	if logLevelJSON != "" {
		var lvl string
		if json.Unmarshal([]byte(logLevelJSON), &lvl) == nil {
			d.LogLevel = lvl
		}
	}
	d.Enabled = enabled == 1
	return &d, nil
}

func (p *Platform) nextRPCID() uint32 {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.rpcSeq++
	if p.rpcSeq == 0 {
		p.rpcSeq = 1
	}
	return p.rpcSeq
}

func jsonValue(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func (p *Platform) getSetting(key, fallback string) string {
	var val string
	err := p.DB.QueryRow(`SELECT value FROM settings WHERE key=?`, key).Scan(&val)
	if err != nil || val == "" {
		return fallback
	}
	return val
}

func (p *Platform) setSetting(key, val string) {
	if _, err := p.DB.Exec(`INSERT INTO settings(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, key, val); err != nil && p.Log != nil {
		p.Log.Warn("failed to set setting", "key", key, "err", err)
	}
}

// IsAccountSuspended returns true if the account with the given ID has status "suspended".
func (p *Platform) IsAccountSuspended(accountID int64) bool {
	if accountID <= 0 {
		return false
	}
	var status string
	err := p.DB.QueryRow(`SELECT status FROM accounts WHERE id=?`, accountID).Scan(&status)
	return err == nil && status == "suspended"
}
