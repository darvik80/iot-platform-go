package mqtt

import (
	"cogitor-iot-platform/internal/protocol"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	mochi "github.com/mochi-mqtt/server/v2"
	"github.com/mochi-mqtt/server/v2/listeners"
	"github.com/mochi-mqtt/server/v2/packets"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/services"
)

// sourceRoot is the project root detected at init time via runtime.Caller.
// Empty in production binaries (source files not available).
var sourceRoot string

func init() {
	if _, f, _, ok := runtime.Caller(0); ok {
		// f = .../internal/mqtt/broker.go → walk up to find go.mod
		dir := filepath.Dir(f)
		for {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				sourceRoot = dir
				return
			}
			parent := filepath.Dir(dir)
			if parent == dir {
				return
			}
			dir = parent
		}
	}
}

// Broker is an in-process MQTT server (mochi). Devices and Node-RED connect here;
// the platform publishes downlinks / rules-bus events via the inline client.
type Broker struct {
	cfg           config.Config
	plat          *services.Platform
	log           *slog.Logger
	server        *mochi.Server
	listenAddr    string
	tlsListenAddr string
	aliasMax      uint16
	ok            atomic.Bool

	sessMu   sync.Mutex
	sessions map[string]*sessMeta
	evMu     sync.Mutex
	events   []models.MQTTEvent
}

func New(cfg config.Config, plat *services.Platform, log *slog.Logger) *Broker {
	if log == nil {
		log = slog.Default()
	}
	return &Broker{cfg: cfg, plat: plat, log: log, sessions: map[string]*sessMeta{}, aliasMax: topicAliasLimit(cfg.MQTT.TopicAliasMax)}
}

func (b *Broker) Connected() bool { return b.ok.Load() }

func (b *Broker) Start() error {
	addr := b.cfg.MQTT.Addr
	if addr == "" {
		addr = ":1883"
	}
	ln, err := listenTCP(addr)
	if err != nil {
		return fmt.Errorf("mqtt listen: %w", err)
	}
	b.listenAddr = ln.Addr().String()

	s := mochi.New(&mochi.Options{
		InlineClient: true,
		Logger:       b.log, // already tagged component=mqtt by the caller
	})
	// Same ceiling is announced in CONNACK and enforced by PublishValidate.
	s.Options.Capabilities.TopicAliasMaximum = b.aliasMax
	if err := s.AddHook(&platHook{b: b}, nil); err != nil {
		_ = ln.Close()
		return fmt.Errorf("mqtt hook: %w", err)
	}
	if err := s.AddListener(listeners.NewNet("tcp", ln)); err != nil {
		_ = ln.Close()
		return fmt.Errorf("mqtt listener: %w", err)
	}
	if b.cfg.MQTT.WSEnabled() {
		ws := normalizeMQTTAddr(b.cfg.MQTT.WSAddr)
		if err := s.AddListener(listeners.NewWebsocket(listeners.Config{ID: "ws", Address: ws})); err != nil {
			_ = ln.Close()
			return fmt.Errorf("mqtt ws listen %s: %w", ws, err)
		}
		b.log.Info("mqtt websocket listening", "addr", ws, "url", b.cfg.MQTT.WSPublicURL(b.cfg.Platform.BrokerHostPublic))
	}
	if b.cfg.MQTT.TLSEnabled() {
		tlsCfg, err := b.loadTLSConfig()
		if err != nil {
			_ = ln.Close()
			return fmt.Errorf("mqtt tls config: %w", err)
		}
		tlsAddr := normalizeMQTTAddr(b.cfg.MQTT.TLSAddr)
		tcpL := listeners.NewTCP(listeners.Config{
			ID:        "tls",
			Address:   tlsAddr,
			TLSConfig: tlsCfg,
		})
		if err := s.AddListener(tcpL); err != nil {
			_ = ln.Close()
			return fmt.Errorf("mqtt tls listen %s: %w", tlsAddr, err)
		}
		b.tlsListenAddr = tlsAddr
		b.log.Info("mqtt tls listening", "addr", tlsAddr, "url", b.cfg.MQTT.TLSPublicURL(b.cfg.Platform.BrokerHostPublic),
			"client_auth", b.cfg.MQTT.TLSClientAuth)
	}
	b.server = s
	errCh := make(chan error, 1)
	go func() {
		if err := s.Serve(); err != nil {
			b.ok.Store(false)
			errCh <- err
			b.log.Error("mqtt broker stopped", "err", err)
		}
	}()
	select {
	case err := <-errCh:
		return fmt.Errorf("mqtt serve: %w", err)
	case <-time.After(150 * time.Millisecond):
	}
	b.ok.Store(true)
	b.log.Info("mqtt broker listening", "addr", b.listenAddr, "ws", b.cfg.MQTT.WSAddr, "tls", b.tlsListenAddr, "topic_alias_max", b.aliasMax)

	// Start stale session cleanup loop
	go b.sessionCleanupLoop()

	return nil
}

func (b *Broker) sessionCleanupLoop() {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	const maxAge = 10 * time.Minute // sessions inactive for 10 minutes are stale
	for range ticker.C {
		if swept := b.sweepStaleSessions(int64(maxAge.Milliseconds())); swept > 0 {
			b.log.Info("swept stale MQTT sessions", "count", swept)
		}
	}
}

// clientAuthMode maps MQTT_TLS_CLIENT_AUTH to the tls.ClientAuthType it selects.
func clientAuthMode(v string) (tls.ClientAuthType, error) {
	switch v {
	case "", "none":
		return tls.NoClientCert, nil
	case "request":
		return tls.VerifyClientCertIfGiven, nil
	case "require":
		return tls.RequireAndVerifyClientCert, nil
	default:
		return tls.NoClientCert, fmt.Errorf("MQTT_TLS_CLIENT_AUTH must be none, request or require, got %q", v)
	}
}

// loadTLSConfig builds a tls.Config from the configured cert/key files.
// MQTT_TLS_CA is the CA devices verify the broker against. Client certificates are
// checked only when MQTT_TLS_CLIENT_AUTH is "request" or "require", so token-only
// devices connect without a certificate by default.
// Paths may be absolute or relative (resolved against the executable directory).
func (b *Broker) loadTLSConfig() (*tls.Config, error) {
	clientAuth, err := clientAuthMode(b.cfg.MQTT.TLSClientAuth)
	if err != nil {
		return nil, err
	}
	certPath := resolveTLSPath(b.cfg.MQTT.TLSCert)
	keyPath := resolveTLSPath(b.cfg.MQTT.TLSKey)

	cert, err := tls.LoadX509KeyPair(certPath, keyPath)
	if err != nil {
		return nil, fmt.Errorf("load cert/key (%s, %s): %w", certPath, keyPath, err)
	}
	cfg := &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	}
	if caFile := b.cfg.MQTT.TLSCA; caFile != "" {
		caPath := resolveTLSPath(caFile)
		caCert, err := os.ReadFile(caPath)
		if err != nil {
			return nil, fmt.Errorf("read CA cert (%s): %w", caPath, err)
		}
		pool := x509.NewCertPool()
		if !pool.AppendCertsFromPEM(caCert) {
			return nil, fmt.Errorf("invalid CA certificate(s)")
		}
		cfg.ClientCAs = pool
	}
	if clientAuth != tls.NoClientCert {
		if cfg.ClientCAs == nil {
			return nil, fmt.Errorf("MQTT_TLS_CLIENT_AUTH=%s needs MQTT_TLS_CA to verify client certificates", b.cfg.MQTT.TLSClientAuth)
		}
		cfg.ClientAuth = clientAuth
	}
	return cfg, nil
}

// resolveTLSPath returns p as-is if absolute, otherwise tries to find it:
//  1. Relative to CWD
//  2. Relative to the source root (detected via runtime.Caller at init)
//  3. Relative to the executable directory
//  4. Falls back to p unchanged
func resolveTLSPath(p string) string {
	if p == "" || filepath.IsAbs(p) {
		return p
	}
	// 1. Try CWD
	if _, err := os.Stat(p); err == nil {
		return p
	}
	// 2. Try source root (works in go run / IDE — source files available)
	if sourceRoot != "" {
		candidate := filepath.Join(sourceRoot, p)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	// 3. Try exe directory (works in Docker/systemd with certs next to binary)
	if exe, err := os.Executable(); err == nil {
		candidate := filepath.Join(filepath.Dir(exe), p)
		if _, err := os.Stat(candidate); err == nil {
			return candidate
		}
	}
	// 4. Return as-is
	return p
}

func (b *Broker) Close() {
	b.ok.Store(false)
	if b.server != nil {
		_ = b.server.Close()
	}
}

func (b *Broker) Publish(topic string, qos byte, retained bool, payload []byte) error {
	if b.server == nil {
		return fmt.Errorf("mqtt broker not started")
	}
	err := b.server.Publish(topic, payload, retained, qos)
	if err != nil {
		b.note("error", "publish", "inline", "", "", topic, err.Error(), len(payload))
		return err
	}
	// Internal rules-bus fan-out echoes one publish per telemetry sample; at
	// INFO that dwarfs every real event in the log.
	level := "info"
	if strings.Contains(topic, "/"+protocol.SegEvents+"/") {
		level = "debug"
	}
	b.note(level, "publish", "inline", "", "", topic, "", len(payload))
	return nil
}

// PublishToUser delivers a publish only to sessions authenticated as username
// that hold a matching subscription. Used for short-style downlinks, whose
// topics (v1/me/...) are identical for every device.
func (b *Broker) PublishToUser(username, topic string, qos byte, payload []byte) error {
	if b.server == nil {
		return fmt.Errorf("mqtt broker not started")
	}
	delivered := 0
	for _, cl := range b.server.Clients.GetAll() {
		if cl.Net.Inline || string(cl.Properties.Username) != username {
			continue
		}
		subQos, ok := matchingSubscription(cl, topic)
		if !ok {
			continue
		}
		out := packets.Packet{
			FixedHeader: packets.FixedHeader{Type: packets.Publish, Qos: min(qos, subQos)},
			TopicName:   topic,
			Payload:     append([]byte(nil), payload...),
			Created:     time.Now().Unix(),
		}
		if out.FixedHeader.Qos > 0 {
			id, err := cl.NextPacketID()
			if err != nil {
				continue
			}
			out.PacketID = uint16(id)
			cl.State.Inflight.Set(out)
		}
		if cl.Closed() {
			continue // queued in inflight for a persistent session
		}
		if err := cl.WritePacket(out); err != nil {
			b.note("warn", "publish", cl.ID, username, cl.Net.Remote, topic, err.Error(), len(payload))
			continue
		}
		delivered++
	}
	b.note("info", "publish", "inline", username, "", topic, fmt.Sprintf("direct to %d session(s)", delivered), len(payload))
	return nil
}

func matchingSubscription(cl *mochi.Client, topic string) (byte, bool) {
	best, found := byte(0), false
	for _, sub := range cl.State.Subscriptions.GetAll() {
		if filterMatches(sub.Filter, topic) {
			if !found || sub.Qos > best {
				best = sub.Qos
			}
			found = true
		}
	}
	return best, found
}

// filterMatches implements MQTT topic filter matching (+ and #).
func filterMatches(filter, topic string) bool {
	if strings.HasPrefix(topic, "$") && (strings.HasPrefix(filter, "+") || strings.HasPrefix(filter, "#")) {
		return false
	}
	fp := strings.Split(filter, "/")
	tp := strings.Split(topic, "/")
	for i, f := range fp {
		if f == "#" {
			return true
		}
		if i >= len(tp) {
			return false
		}
		if f != "+" && f != tp[i] {
			return false
		}
	}
	return len(fp) == len(tp)
}

// sessionIsDevice reports whether user authenticates as the given device:
// the username is a dialect username (product.device) or a raw access token.
func (b *Broker) sessionIsDevice(user string, devicePK int64) bool {
	if user == "" || strings.HasPrefix(user, "extplg_") {
		return false
	}
	if d := b.plat.ResolveByClientID(user); d != nil {
		return d.ID == devicePK
	}
	if d := b.plat.ResolveByToken(user); d != nil {
		return d.ID == devicePK
	}
	return false
}

// PublishToDevice delivers a publish only to sessions of one device,
// resolved through the credential maps. Used for dialects whose downlink
// topics are shared by every device and whose username is the credential
// itself (ThingsBoard), so neither the topic tree nor a static username can
// address them.
func (b *Broker) PublishToDevice(devicePK int64, topic string, qos byte, payload []byte) error {
	if b.server == nil {
		return fmt.Errorf("mqtt broker not started")
	}
	delivered := 0
	for _, cl := range b.server.Clients.GetAll() {
		user := string(cl.Properties.Username)
		if cl.Net.Inline || !b.sessionIsDevice(user, devicePK) {
			continue
		}
		subQos, ok := matchingSubscription(cl, topic)
		if !ok {
			continue
		}
		out := packets.Packet{
			FixedHeader: packets.FixedHeader{Type: packets.Publish, Qos: min(qos, subQos)},
			TopicName:   topic,
			Payload:     append([]byte(nil), payload...),
			Created:     time.Now().Unix(),
		}
		if out.FixedHeader.Qos > 0 {
			id, err := cl.NextPacketID()
			if err != nil {
				continue
			}
			out.PacketID = uint16(id)
			cl.State.Inflight.Set(out)
		}
		if cl.Closed() {
			continue // queued in inflight for a persistent session
		}
		if err := cl.WritePacket(out); err != nil {
			b.note("warn", "publish", cl.ID, user, cl.Net.Remote, topic, err.Error(), len(payload))
			continue
		}
		delivered++
	}
	b.note("info", "publish", "inline", fmt.Sprintf("device:%d", devicePK), "", topic, fmt.Sprintf("direct to %d session(s)", delivered), len(payload))
	return nil
}

// DropDevice disconnects every session of one device (token rotate /
// disable / delete), across every username the device may authenticate as.
func (b *Broker) DropDevice(devicePK int64) {
	if b.server == nil {
		return
	}
	n := 0
	for _, cl := range b.server.Clients.GetAll() {
		if cl.Net.Inline {
			continue
		}
		if b.sessionIsDevice(string(cl.Properties.Username), devicePK) {
			n++
			_ = b.server.DisconnectClient(cl, packets.ErrNotAuthorized)
		}
	}
	if n > 0 {
		b.note("info", "kick", "", fmt.Sprintf("device:%d", devicePK), "", "", fmt.Sprintf("dropped %d session(s) for device %d", n, devicePK), 0)
	}
}
