package services

import (
	"database/sql"
	"errors"

	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/protocol"
)

// refreshDeviceMap re-reads one device and replaces its entries in the broker
// username and access-token lookup maps. A device that was deleted, disabled
// or has no credentials is removed from the maps.
//
// This is the per-device counterpart of ReloadDeviceMaps. Single-device
// changes (create, rotate, edit, enable, delete, attribute updates) use it so
// they do not rescan every device in the platform.
func (p *Platform) refreshDeviceMap(devicePK int64) {
	var d *models.Device
	row := p.DB.QueryRow(deviceSelect+` WHERE d.id=?`, devicePK)
	dev, err := scanDevice(row)
	switch {
	case err == nil:
		d = dev
	case errors.Is(err, sql.ErrNoRows):
		// Deleted: drop the stale entries below and add nothing.
	default:
		p.logger().Error("device map refresh failed", "device_pk", devicePK, "err", err)
		return
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	for k, v := range p.byClientID {
		if v.ID == devicePK {
			delete(p.byClientID, k)
		}
	}
	for k, v := range p.byToken {
		if v.ID == devicePK {
			delete(p.byToken, k)
		}
	}
	if d == nil || !d.Enabled || !hasDeviceCredentials(d) {
		return
	}
	for _, u := range protocol.DialectFor(d.TopicStyle).Usernames(d) {
		p.byClientID[u] = d
	}
	if d.AccessTokenHash != "" {
		p.byToken[d.AccessTokenHash] = d
	}
}

// hasDeviceCredentials mirrors the filter in ReloadDeviceMaps.
func hasDeviceCredentials(d *models.Device) bool {
	return d.AccessTokenHash != "" || (d.TopicStyle == protocol.StyleAlink && d.AlinkSecret != "")
}
