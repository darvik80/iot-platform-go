package mcpbridge

import (
	"context"
	"errors"
	"fmt"

	"cogitor-iot-platform/internal/auth"
	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/services"
)

var errNotFound = errors.New("not found")

// Local calls Platform services in-process (embedded HTTP MCP on the platform).
// Every call is scoped to AccountID; callers must resolve an active membership first.
type Local struct {
	Plat        *services.Platform
	Role        models.Role
	AccountID   int64
	AccountSlug string
	// UserID is the calling user, used to attribute MCP writes in the audit log.
	UserID int64
}

func NewLocal(plat *services.Platform, role models.Role, accountID int64, accountSlug string) *Local {
	return &Local{Plat: plat, Role: role, AccountID: accountID, AccountSlug: accountSlug}
}

func (l *Local) requireWrite() error {
	if !auth.CanWrite(l.Role) {
		return fmt.Errorf("write access required")
	}
	return nil
}

func (l *Local) device(id int64) (*models.Device, error) {
	d, err := l.Plat.GetDevice(id)
	if err != nil || d.AccountID != l.AccountID {
		return nil, errNotFound
	}
	return d, nil
}

func (l *Local) Overview(_ context.Context) (any, error) {
	return l.Plat.Overview(l.AccountID)
}

func (l *Local) ListDevices(_ context.Context, productID, status, q string) (any, error) {
	return l.Plat.ListDevices(l.AccountID, productID, status, q)
}

func (l *Local) GetDevice(_ context.Context, id int64) (any, error) {
	d, err := l.device(id)
	if err != nil {
		return nil, err
	}
	reported, desired, _ := l.Plat.GetAttributes(id)
	latest, _ := l.Plat.LatestTelemetry(id)
	events, _ := l.Plat.ListEvents(l.AccountID, id, "", 0, 0, 20)
	product, _ := l.Plat.GetProduct(d.ProductPK)
	return map[string]any{
		"device": d, "product": product, "reported": reported, "desired": desired,
		"latest_telemetry": latest, "recent_events": events,
		// Same connection block as the HTTP API: MQTT identity and session,
		// CoAP ports and session, transport-aware note.
		"connection": l.Plat.DeviceConnectionInfo(d),
	}, nil
}

func (l *Local) CoAPStatus(_ context.Context) (any, error) {
	return l.Plat.CoAPStatusScoped(l.AccountID), nil
}

func (l *Local) ListEvents(_ context.Context, devicePK int64, severity string, limit int) (any, error) {
	if devicePK > 0 {
		if _, err := l.device(devicePK); err != nil {
			return nil, err
		}
	}
	list, err := l.Plat.ListEvents(l.AccountID, devicePK, severity, 0, 0, limit)
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (l *Local) ListLogs(_ context.Context, devicePK int64, level string, limit int) (any, error) {
	if devicePK > 0 {
		if _, err := l.device(devicePK); err != nil {
			return nil, err
		}
	}
	list, err := l.Plat.ListLogs(l.AccountID, devicePK, level, 0, 0, limit)
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (l *Local) ListFirmware(_ context.Context, productID string) (any, error) {
	list, err := l.Plat.ListFirmware(l.AccountID, productID)
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (l *Local) StartOTA(_ context.Context, devicePK, firmwareID int64, force bool) (any, error) {
	if err := l.requireWrite(); err != nil {
		return nil, err
	}
	d, err := l.device(devicePK)
	if err != nil {
		return nil, err
	}
	if !l.Plat.FirmwareInAccount(l.AccountID, firmwareID) {
		return nil, errNotFound
	}
	job, err := l.Plat.StartOTAJob(d.ID, firmwareID, force)
	if err != nil {
		return nil, err
	}
	l.audit("ota", "device", d.ProductID+"."+d.DeviceID, map[string]any{"firmware_id": firmwareID, "force": force})
	return job, nil
}

func (l *Local) ListOTAJobs(_ context.Context, devicePK int64) (any, error) {
	if devicePK > 0 {
		if _, err := l.device(devicePK); err != nil {
			return nil, err
		}
	}
	list, err := l.Plat.ListOTAJobs(l.AccountID, devicePK)
	if err != nil {
		return nil, err
	}
	return list, nil
}

func (l *Local) CancelOTA(_ context.Context, devicePK int64, module, reason string) error {
	if err := l.requireWrite(); err != nil {
		return err
	}
	d, err := l.device(devicePK)
	if err != nil {
		return err
	}
	if reason == "" {
		reason = "cancelled by operator"
	}
	if err := l.Plat.CancelOTA(d, module, reason); err != nil {
		return err
	}
	l.audit("ota_cancel", "device", d.ProductID+"."+d.DeviceID, map[string]any{"module": module, "reason": reason})
	return nil
}

func (l *Local) FindDeviceID(_ context.Context, productID, deviceID string) (int64, error) {
	d, err := l.Plat.GetDeviceByAccountIdentity(l.AccountSlug, productID, deviceID)
	if err != nil || d.AccountID != l.AccountID {
		return 0, fmt.Errorf("device %s.%s not found", productID, deviceID)
	}
	return d.ID, nil
}

func (l *Local) ListProducts(_ context.Context) (any, error) {
	return l.Plat.ListProducts(l.AccountID)
}

func (l *Local) GetProduct(_ context.Context, id int64) (any, error) {
	p, err := l.Plat.GetProduct(id)
	if err != nil || p.AccountID != l.AccountID {
		return nil, errNotFound
	}
	return p, nil
}

func (l *Local) InvokeRPC(ctx context.Context, devicePK int64, method string, params map[string]any, timeoutMS int, wait bool) (any, error) {
	if err := l.requireWrite(); err != nil {
		return nil, err
	}
	d, err := l.device(devicePK)
	if err != nil {
		return nil, err
	}
	if params == nil {
		params = map[string]any{}
	}
	return l.Plat.InvokeRPC(ctx, d, services.RPCRequest{
		Method:    method,
		Params:    params,
		TimeoutMS: timeoutMS,
	}, wait)
}

func (l *Local) LatestTelemetry(_ context.Context, devicePK int64) (any, error) {
	if _, err := l.device(devicePK); err != nil {
		return nil, err
	}
	return l.Plat.LatestTelemetry(devicePK)
}

func (l *Local) GetAttributes(_ context.Context, devicePK int64) (any, error) {
	if _, err := l.device(devicePK); err != nil {
		return nil, err
	}
	reported, desired, err := l.Plat.GetAttributes(devicePK)
	if err != nil {
		return nil, err
	}
	return map[string]any{"reported": reported, "desired": desired}, nil
}

func (l *Local) SetDesired(_ context.Context, devicePK int64, attrs map[string]any) (any, error) {
	if err := l.requireWrite(); err != nil {
		return nil, err
	}
	d, err := l.device(devicePK)
	if err != nil {
		return nil, err
	}
	if err := l.Plat.SetDesired(d, attrs, true); err != nil {
		return nil, err
	}
	return attrs, nil
}

func (l *Local) ListDashboards(_ context.Context) (any, error) {
	return l.Plat.ListMonitoringDashboards(l.AccountID)
}

func (l *Local) GetDashboard(_ context.Context, id int64) (any, error) {
	return l.Plat.GetMonitoringDashboard(l.AccountID, id)
}

func (l *Local) ListMonitoringMetrics(_ context.Context, devicePK int64) (any, error) {
	if _, err := l.device(devicePK); err != nil {
		return nil, err
	}
	return l.Plat.MonitoringMetrics(l.AccountID, devicePK)
}

func (l *Local) CreateDashboard(_ context.Context, name string, widgets []models.MonitoringWidget) (any, error) {
	if err := l.requireWrite(); err != nil {
		return nil, err
	}
	return l.Plat.SaveMonitoringDashboard(l.AccountID, 0, models.MonitoringDashboard{
		Name:    name,
		Widgets: widgets,
	})
}

func (l *Local) UpdateDashboard(_ context.Context, id int64, name string, version int64, widgets []models.MonitoringWidget) (any, error) {
	if err := l.requireWrite(); err != nil {
		return nil, err
	}
	cur, err := l.Plat.GetMonitoringDashboard(l.AccountID, id)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = cur.Name
	}
	if version <= 0 {
		version = cur.Version
	}
	if widgets == nil {
		widgets = cur.Widgets
	}
	return l.Plat.SaveMonitoringDashboard(l.AccountID, id, models.MonitoringDashboard{
		Name:    name,
		Version: version,
		Widgets: widgets,
	})
}

func (l *Local) DeleteDashboard(_ context.Context, id int64) error {
	if err := l.requireWrite(); err != nil {
		return err
	}
	return l.Plat.DeleteMonitoringDashboard(l.AccountID, id)
}
