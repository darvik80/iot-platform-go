package coap

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"

	piondtls "github.com/pion/dtls/v3"
	"github.com/plgd-dev/go-coap/v3/dtls"
	dtlsServer "github.com/plgd-dev/go-coap/v3/dtls/server"
	"github.com/plgd-dev/go-coap/v3/message"
	"github.com/plgd-dev/go-coap/v3/message/codes"
	"github.com/plgd-dev/go-coap/v3/mux"
	coapNet "github.com/plgd-dev/go-coap/v3/net"
	"github.com/plgd-dev/go-coap/v3/options"
	"github.com/plgd-dev/go-coap/v3/udp"
	udpServer "github.com/plgd-dev/go-coap/v3/udp/server"

	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/db"
	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/services"
)

// Server hosts plain UDP (:5683) and/or DTLS PSK (:5684) CoAP endpoints for devices.
type Server struct {
	cfg  config.CoAPConfig
	plat *services.Platform
	log  *slog.Logger

	mu      sync.Mutex
	devices map[int64]*deviceState
	events  []models.CoAPEvent

	udpSrv  *udpServer.Server
	udpConn *coapNet.UDPConn
	dtlsSrv *dtlsServer.Server
	dtlsLn  net.Listener

	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func New(cfg config.CoAPConfig, plat *services.Platform, log *slog.Logger) *Server {
	return &Server{
		cfg:     cfg,
		plat:    plat,
		log:     log,
		devices: make(map[int64]*deviceState),
	}
}

// pskForDevice returns the DTLS-PSK key for an authenticated identity. A separate
// DTLS-PSK key (hex, 32 bytes) wins when the device has one. Otherwise the legacy
// key is used: the alink secret, or the stored SHA-256 of the access token, which
// STM32 firmware derives on the device.
func pskForDevice(d *models.Device) ([]byte, error) {
	if d == nil || !d.Enabled {
		return nil, errors.New("unknown or disabled device")
	}
	if d.DTLSPSK != "" {
		key, err := hex.DecodeString(d.DTLSPSK)
		if err != nil || len(key) != 32 {
			return nil, errors.New("invalid dtls psk")
		}
		return key, nil
	}
	if d.AlinkSecret != "" {
		return []byte(d.AlinkSecret), nil
	}
	return []byte(d.AccessTokenHash), nil
}

// Start launches configured CoAP listeners (plain UDP and/or DTLS PSK).
func (s *Server) Start(ctx context.Context) error {
	if !s.cfg.Enabled {
		return nil
	}
	runCtx, cancel := context.WithCancel(ctx)
	s.cancel = cancel

	router := mux.NewRouter()
	router.DefaultHandle(mux.HandlerFunc(s.handleRequest))

	if strings.TrimSpace(s.cfg.Addr) != "" {
		l, err := coapNet.NewListenUDP("udp", s.cfg.Addr)
		if err != nil {
			cancel()
			return err
		}
		srv := udp.NewServer(options.WithMux(router))
		s.udpConn = l
		s.udpSrv = srv
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			if err := srv.Serve(l); err != nil && runCtx.Err() == nil && s.log != nil {
				s.log.Warn("coap udp server stopped", "err", err)
			}
		}()
		if s.log != nil {
			s.log.Info("coap udp listening", "addr", l.LocalAddr().String())
		}
	}

	if strings.TrimSpace(s.cfg.DTLSAddr) != "" {
		dtlsCfg := &piondtls.Config{
			PSK: func(hint []byte) ([]byte, error) {
				return pskForDevice(s.plat.ResolveByClientID(string(hint)))
			},
			PSKIdentityHint: []byte("cogitor-iot"),
			CipherSuites: []piondtls.CipherSuiteID{
				piondtls.TLS_PSK_WITH_AES_128_CCM_8,
				piondtls.TLS_PSK_WITH_AES_128_GCM_SHA256,
			},
		}
		ln, err := coapNet.NewDTLSListener("udp", s.cfg.DTLSAddr, dtlsCfg)
		if err != nil {
			s.Close()
			return err
		}
		srv := dtls.NewServer(options.WithMux(router))
		s.dtlsLn = ln
		s.dtlsSrv = srv
		s.wg.Add(1)
		go func() {
			defer s.wg.Done()
			if err := srv.Serve(ln); err != nil && runCtx.Err() == nil && s.log != nil {
				s.log.Warn("coap dtls server stopped", "err", err)
			}
		}()
		if s.log != nil {
			s.log.Info("coap dtls listening", "addr", ln.Addr().String())
		}
	}

	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.sweepLoop(runCtx)
	}()

	return nil
}

// UDPAddr returns the actual bound UDP address (useful in tests with :0).
func (s *Server) UDPAddr() string {
	if s.udpConn == nil {
		return ""
	}
	return s.udpConn.LocalAddr().String()
}

// DTLSAddr returns the actual bound DTLS address (useful in tests with :0).
func (s *Server) DTLSAddr() string {
	if s.dtlsLn == nil {
		return ""
	}
	return s.dtlsLn.Addr().String()
}

func (s *Server) Close() {
	if s.cancel != nil {
		s.cancel()
	}
	if s.udpSrv != nil {
		s.udpSrv.Stop()
	}
	if s.udpConn != nil {
		_ = s.udpConn.Close()
	}
	if s.dtlsSrv != nil {
		s.dtlsSrv.Stop()
	}
	if s.dtlsLn != nil {
		_ = s.dtlsLn.Close()
	}
	s.wg.Wait()
}

func (s *Server) handleRequest(w mux.ResponseWriter, r *mux.Message) {
	recv := db.NowMS()
	path, _ := r.Options().Path()
	path = strings.TrimPrefix(path, "/")

	d, subPath := s.authenticate(w.Conn(), r, path)
	remote := ""
	if w.Conn() != nil && w.Conn().RemoteAddr() != nil {
		remote = w.Conn().RemoteAddr().String()
	}
	if d == nil || !d.Enabled {
		s.note(0, "warn", "auth_fail", "", remote, path, "unauthorized", 0)
		_ = w.SetResponse(codes.Unauthorized, message.TextPlain, bytes.NewReader([]byte("unauthorized")))
		return
	}

	transport := "coap"
	if w.Conn() != nil {
		if _, ok := w.Conn().NetConn().(*piondtls.Conn); ok {
			transport = "coaps"
		}
	}
	s.touchDevice(d, remote, transport)

	reqCF, cfErr := r.Options().ContentFormat()
	hasCF := cfErr == nil
	accept, accErr := r.Options().Accept()
	hasAccept := accErr == nil
	preferCBOR := wantCBOR(accept, hasAccept, reqCF, hasCF)

	var rawBody []byte
	if r.Body() != nil {
		var err error
		rawBody, err = io.ReadAll(r.Body())
		if err != nil {
			_ = w.SetResponse(codes.BadRequest, message.TextPlain, bytes.NewReader([]byte("read body failed")))
			return
		}
	}
	jsonBody, err := decodeToJSON(reqCF, hasCF, rawBody)
	if err != nil {
		s.note(d.AccountID, "warn", "bad_payload", d.ProductID+"."+d.DeviceID, remote, subPath, err.Error(), len(rawBody))
		_ = w.SetResponse(codes.BadRequest, message.TextPlain, bytes.NewReader([]byte(err.Error())))
		return
	}
	s.note(d.AccountID, "info", "request", d.ProductID+"."+d.DeviceID, remote, r.Code().String()+" /"+subPath, "", len(rawBody))

	switch subPath {
	case "v1/t", "telemetry":
		if r.Code() != codes.POST && r.Code() != codes.PUT {
			_ = w.SetResponse(codes.MethodNotAllowed, message.TextPlain, nil)
			return
		}
		if err := s.plat.StoreTelemetry(d, jsonBody); err != nil {
			_ = w.SetResponse(codes.BadRequest, message.TextPlain, bytes.NewReader([]byte(err.Error())))
			return
		}
		_ = w.SetResponse(codes.Changed, message.TextPlain, nil)

	case "v1/a", "attributes":
		switch r.Code() {
		case codes.POST, codes.PUT:
			var attrs map[string]any
			if err := json.Unmarshal(jsonBody, &attrs); err != nil {
				_ = w.SetResponse(codes.BadRequest, message.TextPlain, bytes.NewReader([]byte("invalid json")))
				return
			}
			if err := s.plat.MergeReported(d, attrs); err != nil {
				_ = w.SetResponse(codes.InternalServerError, message.TextPlain, bytes.NewReader([]byte(err.Error())))
				return
			}
			_ = w.SetResponse(codes.Changed, message.TextPlain, nil)
		case codes.GET:
			_, desired, err := s.plat.GetAttributes(d.ID)
			if err != nil {
				_ = w.SetResponse(codes.InternalServerError, message.TextPlain, bytes.NewReader([]byte(err.Error())))
				return
			}
			b, _ := json.Marshal(desired)
			s.writePayload(w, codes.Content, preferCBOR, b)
		default:
			_ = w.SetResponse(codes.MethodNotAllowed, message.TextPlain, nil)
		}

	case "v1/e":
		if r.Code() != codes.POST && r.Code() != codes.PUT {
			_ = w.SetResponse(codes.MethodNotAllowed, message.TextPlain, nil)
			return
		}
		if err := s.plat.StoreEvent(d, jsonBody); err != nil {
			_ = w.SetResponse(codes.BadRequest, message.TextPlain, bytes.NewReader([]byte(err.Error())))
			return
		}
		_ = w.SetResponse(codes.Changed, message.TextPlain, nil)

	case "v1/l":
		if r.Code() != codes.POST && r.Code() != codes.PUT {
			_ = w.SetResponse(codes.MethodNotAllowed, message.TextPlain, nil)
			return
		}
		if err := s.plat.StoreLogs(d, jsonBody); err != nil {
			_ = w.SetResponse(codes.BadRequest, message.TextPlain, bytes.NewReader([]byte(err.Error())))
			return
		}
		_ = w.SetResponse(codes.Changed, message.TextPlain, nil)

	case "v1/s":
		if r.Code() != codes.POST && r.Code() != codes.PUT {
			_ = w.SetResponse(codes.MethodNotAllowed, message.TextPlain, nil)
			return
		}
		var st struct {
			Online bool   `json:"online"`
			Reason string `json:"reason"`
		}
		if len(jsonBody) > 0 && json.Unmarshal(jsonBody, &st) == nil && !st.Online {
			reason := st.Reason
			if reason == "" {
				reason = "coap_offline"
			}
			s.plat.MarkOffline(d, reason)
		}
		_ = w.SetResponse(codes.Changed, message.TextPlain, nil)

	case "v1/ntp":
		var req struct {
			DeviceSendTime int64 `json:"deviceSendTime"`
		}
		if len(jsonBody) > 0 {
			_ = json.Unmarshal(jsonBody, &req)
		}
		resp, _ := json.Marshal(map[string]any{
			"deviceSendTime": req.DeviceSendTime,
			"serverRecvTime": recv,
			"serverSendTime": db.NowMS(),
		})
		s.writePayload(w, codes.Content, preferCBOR, resp)

	case "v1/r/res":
		if r.Code() != codes.POST && r.Code() != codes.PUT {
			_ = w.SetResponse(codes.MethodNotAllowed, message.TextPlain, nil)
			return
		}
		_ = s.plat.CompleteRPC(d, jsonBody)
		_ = w.SetResponse(codes.Changed, message.TextPlain, nil)

	case "v1/o/ver":
		if r.Code() != codes.POST && r.Code() != codes.PUT {
			_ = w.SetResponse(codes.MethodNotAllowed, message.TextPlain, nil)
			return
		}
		if err := s.plat.HandleOTAVersion(d, jsonBody); err != nil {
			_ = w.SetResponse(codes.BadRequest, message.TextPlain, bytes.NewReader([]byte(err.Error())))
			return
		}
		_ = w.SetResponse(codes.Changed, message.TextPlain, nil)

	case "v1/o/prog":
		if r.Code() != codes.POST && r.Code() != codes.PUT {
			_ = w.SetResponse(codes.MethodNotAllowed, message.TextPlain, nil)
			return
		}
		if err := s.plat.HandleOTAProgress(d, jsonBody); err != nil {
			_ = w.SetResponse(codes.BadRequest, message.TextPlain, bytes.NewReader([]byte(err.Error())))
			return
		}
		_ = w.SetResponse(codes.Changed, message.TextPlain, nil)

	case "v1/a/upd", "v1/r/cmd", "v1/o/upd":
		if r.Code() != codes.GET {
			_ = w.SetResponse(codes.MethodNotAllowed, message.TextPlain, nil)
			return
		}
		resource := strings.TrimPrefix(subPath, "v1/")
		obs, obsErr := r.Options().Observe()
		if obsErr == nil {
			if obs == 0 {
				s.registerObserver(d, resource, w.Conn(), r.Token(), preferCBOR)
				msg := w.Conn().AcquireMessage(r.Context())
				defer w.Conn().ReleaseMessage(msg)
				msg.SetCode(codes.Content)
				msg.SetToken(r.Token())
				msg.SetObserve(1)
				mt, body, _ := encodeResponse(preferCBOR, []byte("{}"))
				msg.SetContentFormat(mt)
				msg.SetBody(bytes.NewReader(body))
				_ = w.Conn().WriteMessage(msg)
				return
			}
			if obs == 1 {
				s.unregisterObserver(d.ID, resource)
				_ = w.SetResponse(codes.Content, message.AppJSON, bytes.NewReader([]byte("{}")))
				return
			}
		}
		// Polling GET: return oldest queued downlink item, or 2.04 Changed if empty.
		if payload, ok := s.popQueued(d.ID, resource); ok {
			s.writePayload(w, codes.Content, preferCBOR, payload)
			return
		}
		_ = w.SetResponse(codes.Changed, message.TextPlain, nil)

	default:
		_ = w.SetResponse(codes.NotFound, message.TextPlain, bytes.NewReader([]byte("not found")))
	}
}

func (s *Server) writePayload(w mux.ResponseWriter, code codes.Code, preferCBOR bool, jsonBody []byte) {
	mt, body, err := encodeResponse(preferCBOR, jsonBody)
	if err != nil {
		_ = w.SetResponse(codes.InternalServerError, message.TextPlain, bytes.NewReader([]byte(err.Error())))
		return
	}
	_ = w.SetResponse(code, mt, bytes.NewReader(body))
}

// authenticate resolves the device from:
// 1. ThingsBoard-style path: api/v1/{token}/{subPath}
// 2. Query parameter: ?token=...
// 3. DTLS PSK peer identity (if connected over CoAPS)
func (s *Server) authenticate(cc mux.Conn, r *mux.Message, path string) (*models.Device, string) {
	// 1. ThingsBoard-style path: api/v1/{token}/telemetry | attributes
	if strings.HasPrefix(path, "api/v1/") {
		rest := strings.TrimPrefix(path, "api/v1/")
		if idx := strings.IndexByte(rest, '/'); idx > 0 {
			tok := rest[:idx]
			sub := rest[idx+1:]
			if d := s.plat.ResolveByToken(tok); d != nil {
				return d, sub
			}
		}
	}

	// 2. Query parameter ?token=...
	if queries, err := r.Options().Queries(); err == nil {
		for _, q := range queries {
			if strings.HasPrefix(q, "token=") {
				tok := strings.TrimPrefix(q, "token=")
				if d := s.plat.ResolveByToken(tok); d != nil {
					return d, path
				}
			}
		}
	}

	// 3. DTLS PSK peer identity
	if cc != nil {
		if nc := cc.NetConn(); nc != nil {
			if dc, ok := nc.(*piondtls.Conn); ok {
				if state, ok := dc.ConnectionState(); ok && len(state.IdentityHint) > 0 {
					if d := s.plat.ResolveByClientID(string(state.IdentityHint)); d != nil {
						return d, path
					}
				}
			}
		}
	}

	return nil, path
}
