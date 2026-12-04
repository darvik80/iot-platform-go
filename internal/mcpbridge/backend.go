package mcpbridge

import (
	"context"

	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/services"
)

// Backend is the platform surface used by MCP tools.
// *Local calls services in-process, scoped to the caller's active account.
type Backend interface {
	Overview(ctx context.Context) (any, error)
	ListDevices(ctx context.Context, productID, status, q string) (any, error)
	GetDevice(ctx context.Context, id int64) (any, error)
	FindDeviceID(ctx context.Context, productID, deviceID string) (int64, error)
	ListProducts(ctx context.Context) (any, error)
	GetProduct(ctx context.Context, id int64) (any, error)
	InvokeRPC(ctx context.Context, devicePK int64, method string, params map[string]any, timeoutMS int, wait bool) (any, error)
	LatestTelemetry(ctx context.Context, devicePK int64) (any, error)
	GetAttributes(ctx context.Context, devicePK int64) (any, error)
	SetDesired(ctx context.Context, devicePK int64, attrs map[string]any) (any, error)

	ListDashboards(ctx context.Context) (any, error)
	GetDashboard(ctx context.Context, id int64) (any, error)
	ListMonitoringMetrics(ctx context.Context, devicePK int64) (any, error)
	CreateDashboard(ctx context.Context, name string, widgets []models.MonitoringWidget) (any, error)
	UpdateDashboard(ctx context.Context, id int64, name string, version int64, widgets []models.MonitoringWidget) (any, error)
	DeleteDashboard(ctx context.Context, id int64) error

	CreateDevice(ctx context.Context, in services.DeviceInput) (any, error)
	UpdateDevice(ctx context.Context, id int64, in DeviceUpdate) (any, error)
	DeleteDevice(ctx context.Context, id int64) error
	SetDeviceEnabled(ctx context.Context, id int64, enabled bool) error
	RotateDeviceToken(ctx context.Context, id int64, dtlsPSK bool) (any, error)

	CreateProduct(ctx context.Context, in services.ProductInput) (any, error)
	UpdateProduct(ctx context.Context, id int64, in ProductUpdate) (any, error)
	DeleteProduct(ctx context.Context, id int64) error

	// CoAPStatus is the CoAP listener state plus this account's CoAP sessions and events.
	CoAPStatus(ctx context.Context) (any, error)
	// ListEvents and ListLogs take devicePK 0 for all devices in the account.
	ListEvents(ctx context.Context, devicePK int64, severity string, limit int) (any, error)
	ListLogs(ctx context.Context, devicePK int64, level string, limit int) (any, error)

	ListFirmware(ctx context.Context, productID string) (any, error)
	StartOTA(ctx context.Context, devicePK, firmwareID int64, force bool) (any, error)
	// ListOTAJobs takes devicePK 0 for all devices in the account.
	ListOTAJobs(ctx context.Context, devicePK int64) (any, error)
	CancelOTA(ctx context.Context, devicePK int64, module, reason string) error
}

// DeviceUpdate is a partial device update: nil fields are left unchanged.
type DeviceUpdate struct {
	Name        *string
	Description *string
	Tags        []string
	TopicStyle  *string
	AlinkSecret *string
	AutoOTA     *bool
	CollectLogs *bool
	LogLevel    *string
}

// ProductUpdate is a partial product update: nil fields are left unchanged.
// A nil slice keeps the current schema; an empty non-nil slice clears it.
type ProductUpdate struct {
	Name              *string
	Description       *string
	TopicStyleDefault *string
	AutoOTA           *bool
	Methods           []models.ProductMethod
	Metrics           []models.ProductMetric
	Attributes        []models.ProductAttribute
}
