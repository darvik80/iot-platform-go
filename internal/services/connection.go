package services

import (
	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/protocol"
)

// CoAPClientByDevice returns the live CoAP session of a device, or nil when
// the device is not currently talking CoAP (UDP or DTLS).
func (p *Platform) CoAPClientByDevice(devicePK int64) *models.CoAPClient {
	for _, c := range p.CoAPStatus().Clients {
		if c.DevicePK == devicePK {
			cc := c
			return &cc
		}
	}
	return nil
}

// CoAPStatusScoped returns the CoAP status limited to one account. Pass
// accountID 0 only for platform administrators to get the unfiltered view.
func (p *Platform) CoAPStatusScoped(accountID int64) models.CoAPStatus {
	st := p.CoAPStatus()
	if accountID <= 0 {
		return st
	}
	clients := make([]models.CoAPClient, 0, len(st.Clients))
	for _, c := range st.Clients {
		if c.AccountID == accountID {
			clients = append(clients, c)
		}
	}
	events := make([]models.CoAPEvent, 0, len(st.Events))
	for _, e := range st.Events {
		if e.AccountID == accountID {
			events = append(events, e)
		}
	}
	st.Clients = clients
	st.ClientCount = len(clients)
	st.Events = events
	return st
}

// DeviceConnectionInfo describes how a device connects to the platform:
// the MQTT identity and broker, the CoAP ports, and the live session on
// each transport. It is shared by the HTTP API and the MCP bridge so both
// report the same picture.
func (p *Platform) DeviceConnectionInfo(d *models.Device) map[string]any {
	dl := protocol.DialectFor(d.TopicStyle)
	username := dl.CredsUsername(d.ProductID, d.DeviceID, "")
	var mqttSession *models.MQTTClient
	if username != "" {
		mqttSession = p.MQTTClientByUser(username)
	} else {
		// ThingsBoard sessions connect with the raw token as the username.
		mqttSession = p.MQTTClientByTokenPrefix(d.TokenPrefix)
	}
	host := p.Cfg.Platform.BrokerHostPublic
	return map[string]any{
		"client_id":      username,
		"username":       username,
		"broker_host":    host,
		"broker_port":    p.Cfg.MQTT.PublicPort(),
		"broker_ws_url":  p.Cfg.MQTT.WSPublicURL(host),
		"broker_ws_port": p.Cfg.MQTT.WSPublicPort(),
		"coap_enabled":   p.Cfg.CoAP.Enabled,
		"coap_port":      p.Cfg.CoAP.PublicUDPPort(),
		"coap_dtls_port": p.Cfg.CoAP.PublicDTLSPortNum(),
		"topic_style":    d.TopicStyle,
		"token_prefix":   d.TokenPrefix,
		"note":           dl.ConnectNote(),
		"mqtt_session":   mqttSession,
		"coap_session":   p.CoAPClientByDevice(d.ID),
	}
}
