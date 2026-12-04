package coap

import (
	"bytes"
	"context"
	"time"

	"github.com/plgd-dev/go-coap/v3/message"
	"github.com/plgd-dev/go-coap/v3/message/codes"
	"github.com/plgd-dev/go-coap/v3/message/pool"
	"github.com/plgd-dev/go-coap/v3/mux"

	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/protocol"
)

const (
	resAttrUpdate = "a/upd"
	resRPCCmd     = "r/cmd"
	resOTAUpdate  = "o/upd"

	maxQueuePerResource = 32
)

func downlinkResource(capability, operation string) string {
	switch {
	case capability == protocol.CapAttributes && operation == protocol.OpUpdate:
		return resAttrUpdate
	case capability == protocol.CapRPC && operation == protocol.OpRequest:
		return resRPCCmd
	case capability == protocol.CapOTA && (operation == protocol.OpUpdate || operation == protocol.OpCancel):
		return resOTAUpdate
	default:
		return ""
	}
}

type observer struct {
	cc         mux.Conn
	token      message.Token
	preferCBOR bool
	obsSeq     uint32
}

type downlinkItem struct {
	payload []byte
	ts      time.Time
}

type deviceState struct {
	device    *models.Device
	lastSeen  time.Time
	remote    string
	observers map[string]*observer      // resource -> active observer
	queues    map[string][]downlinkItem // resource -> pending items for polling
}

func (s *Server) touchDevice(d *models.Device, remote, transport string) {
	if d == nil {
		return
	}
	now := time.Now()
	s.mu.Lock()
	st, ok := s.devices[d.ID]
	if !ok {
		st = &deviceState{
			device:    d,
			observers: make(map[string]*observer),
			queues:    make(map[string][]downlinkItem),
		}
		s.devices[d.ID] = st
	} else {
		st.device = d
	}
	wasOffline := d.Status != "online"
	st.lastSeen = now
	if remote != "" {
		st.remote = remote
	}
	s.mu.Unlock()

	if wasOffline {
		s.plat.MarkOnlineVia(d, transport)
	} else {
		s.plat.TouchSeen(d)
	}
}

// registerObserver adds or replaces an RFC 7641 Observe subscription for (device, resource).
func (s *Server) registerObserver(d *models.Device, resource string, cc mux.Conn, token message.Token, preferCBOR bool) {
	tokCopy := append(message.Token(nil), token...)
	s.mu.Lock()
	st, ok := s.devices[d.ID]
	if !ok {
		st = &deviceState{
			device:    d,
			lastSeen:  time.Now(),
			observers: make(map[string]*observer),
			queues:    make(map[string][]downlinkItem),
		}
		s.devices[d.ID] = st
	}
	st.observers[resource] = &observer{
		cc:         cc,
		token:      tokCopy,
		preferCBOR: preferCBOR,
		obsSeq:     1,
	}
	// Drain any queued polling items immediately on observe registration.
	pending := st.queues[resource]
	delete(st.queues, resource)
	s.mu.Unlock()

	for _, it := range pending {
		s.notifyObserver(d.ID, resource, it.payload)
	}
}

func (s *Server) unregisterObserver(devicePK int64, resource string) {
	s.mu.Lock()
	if st, ok := s.devices[devicePK]; ok {
		delete(st.observers, resource)
	}
	s.mu.Unlock()
}

// popQueued pops the oldest pending downlink item for polling devices.
func (s *Server) popQueued(devicePK int64, resource string) ([]byte, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	st, ok := s.devices[devicePK]
	if !ok {
		return nil, false
	}
	q := st.queues[resource]
	if len(q) == 0 {
		return nil, false
	}
	item := q[0]
	if len(q) == 1 {
		delete(st.queues, resource)
	} else {
		st.queues[resource] = q[1:]
	}
	return item.payload, true
}

// DeliverDownlink implements services.DownlinkSink.
// If the device has an active Observe subscription for the resource, it pushes
// immediately; otherwise it queues the payload for the next polling GET.
func (s *Server) DeliverDownlink(d *models.Device, capability, operation string, payload []byte) bool {
	if d == nil {
		return false
	}
	resource := downlinkResource(capability, operation)
	if resource == "" {
		return false
	}
	bodyCopy := append([]byte(nil), payload...)

	s.mu.Lock()
	st, ok := s.devices[d.ID]
	if !ok {
		// Device hasn't talked to CoAP yet — still queue if it's a sleepy CoAP device?
		// Only queue for devices that have been seen on CoAP so MQTT-only devices don't accumulate queues.
		s.mu.Unlock()
		return false
	}
	_, hasObs := st.observers[resource]
	if !hasObs {
		q := st.queues[resource]
		if len(q) >= maxQueuePerResource {
			q = q[1:]
		}
		st.queues[resource] = append(q, downlinkItem{payload: bodyCopy, ts: time.Now()})
		s.mu.Unlock()
		return true
	}
	s.mu.Unlock()

	if err := s.notifyObserver(d.ID, resource, bodyCopy); err != nil {
		// Observer connection died — remove it and queue for polling fallback.
		s.mu.Lock()
		if st, ok := s.devices[d.ID]; ok {
			delete(st.observers, resource)
			q := st.queues[resource]
			if len(q) >= maxQueuePerResource {
				q = q[1:]
			}
			st.queues[resource] = append(q, downlinkItem{payload: bodyCopy, ts: time.Now()})
		}
		s.mu.Unlock()
	}
	return true
}

func (s *Server) notifyObserver(devicePK int64, resource string, jsonPayload []byte) error {
	s.mu.Lock()
	st, ok := s.devices[devicePK]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	obs, ok := st.observers[resource]
	if !ok {
		s.mu.Unlock()
		return nil
	}
	obs.obsSeq++
	seq := obs.obsSeq
	cc := obs.cc
	tok := obs.token
	preferCBOR := obs.preferCBOR
	s.mu.Unlock()

	mt, body, err := encodeResponse(preferCBOR, jsonPayload)
	if err != nil {
		return err
	}
	msg := pool.NewMessage(context.Background())
	msg.SetCode(codes.Content)
	msg.SetToken(tok)
	msg.SetObserve(seq)
	msg.SetContentFormat(mt)
	msg.SetBody(bytes.NewReader(body))
	return cc.WriteMessage(msg)
}

// DropDevice implements services.DownlinkSink.
func (s *Server) DropDevice(devicePK int64) {
	s.mu.Lock()
	delete(s.devices, devicePK)
	s.mu.Unlock()
}

func (s *Server) note(accountID int64, level, kind, device, remote, resource, msg string, nbytes int) {
	ev := models.CoAPEvent{
		TS:        time.Now().UnixMilli(),
		AccountID: accountID,
		Level:     level,
		Kind:      kind,
		Device:    device,
		Remote:    remote,
		Resource:  resource,
		Message:   msg,
		Bytes:     nbytes,
	}
	s.mu.Lock()
	const maxEvents = 200
	if len(s.events) >= maxEvents {
		s.events = append(s.events[1:], ev)
	} else {
		s.events = append(s.events, ev)
	}
	s.mu.Unlock()
}

// Status implements services.DownlinkSink and returns a snapshot for GET /api/v1/coap.
func (s *Server) Status() models.CoAPStatus {
	s.mu.Lock()
	defer s.mu.Unlock()

	clients := make([]models.CoAPClient, 0, len(s.devices))
	for _, st := range s.devices {
		obs := make([]string, 0, len(st.observers))
		for res := range st.observers {
			obs = append(obs, "/v1/"+res)
		}
		queued := 0
		for _, q := range st.queues {
			queued += len(q)
		}
		clients = append(clients, models.CoAPClient{
			DevicePK:   st.device.ID,
			AccountID:  st.device.AccountID,
			ProductID:  st.device.ProductID,
			DeviceID:   st.device.DeviceID,
			Remote:     st.remote,
			Observers:  obs,
			Queued:     queued,
			LastSeenAt: st.lastSeen.UnixMilli(),
		})
	}

	events := make([]models.CoAPEvent, len(s.events))
	for i := range s.events {
		events[len(s.events)-1-i] = s.events[i]
	}

	udpAddr := s.UDPAddr()
	dtlsAddr := s.DTLSAddr()
	return models.CoAPStatus{
		Listening:   udpAddr != "" || dtlsAddr != "",
		UDPAddr:     udpAddr,
		DTLSAddr:    dtlsAddr,
		ClientCount: len(clients),
		Clients:     clients,
		Events:      events,
	}
}

// staleDevices removes and returns the devices that have not been heard from since
// cutoff. Observers do not count as activity: a silent device is offline even when
// it still holds an Observe registration. The caller holds s.mu.
func staleDevices(states map[int64]*deviceState, cutoff time.Time) []*models.Device {
	var out []*models.Device
	for id, st := range states {
		if st.lastSeen.Before(cutoff) {
			out = append(out, st.device)
			delete(states, id)
		}
	}
	return out
}

// sweepLoop marks idle CoAP devices offline after IdleTimeout.
func (s *Server) sweepLoop(ctx context.Context) {
	timeout := s.cfg.IdleTimeout
	if timeout <= 0 {
		timeout = 180 * time.Second
	}
	interval := timeout / 3
	if interval < 5*time.Second {
		interval = 5 * time.Second
	}
	if interval > 30*time.Second {
		interval = 30 * time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			cutoff := time.Now().Add(-timeout)
			s.mu.Lock()
			expired := staleDevices(s.devices, cutoff)
			s.mu.Unlock()
			for _, d := range expired {
				s.plat.MarkOffline(d, "coap_timeout")
			}
		}
	}
}
