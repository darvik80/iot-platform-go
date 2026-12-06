package mcpbridge

import (
	"context"
	"fmt"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const (
	defaultListLimit = 50
	maxListLimit     = 500
)

func clampLimit(n int) int {
	switch {
	case n <= 0:
		return defaultListLimit
	case n > maxListLimit:
		return maxListLimit
	}
	return n
}

// optionalDeviceID resolves a device when one is given and returns 0 (all
// devices in the account) when no device identifier was supplied.
func optionalDeviceID(ctx context.Context, b Backend, id int64, productID, deviceID string) (int64, error) {
	if id == 0 && productID == "" && deviceID == "" {
		return 0, nil
	}
	return resolveDeviceID(ctx, b, id, productID, deviceID)
}

// registerOpsTools exposes CoAP status, device events and device logs.
func registerOpsTools(s *mcp.Server, backend Backend) {
	type emptyIn struct{}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "get_coap_status",
		Description: "CoAP status for this account: listener state (UDP and DTLS addresses), active CoAP devices (remote address, Observe observers, queued downlinks, last seen) and recent CoAP events. Devices connected over CoAP also show coap_session in get_device.connection.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ emptyIn) (*mcp.CallToolResult, any, error) {
		out, err := backend.CoAPStatus(ctx)
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})

	type listEventsIn struct {
		ID        int64  `json:"id,omitempty" jsonschema:"device primary key (optional)"`
		ProductID string `json:"product_id,omitempty" jsonschema:"product_id, used with device_id (optional)"`
		DeviceID  string `json:"device_id,omitempty" jsonschema:"device_id, used with product_id (optional)"`
		Severity  string `json:"severity,omitempty" jsonschema:"filter: info|warning|error|critical (optional)"`
		Limit     int    `json:"limit,omitempty" jsonschema:"max rows, default 50, max 500"`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_events",
		Description: "List device events, newest first: connects (with transport mqtt/coap/coaps), disconnects, OTA, rules-bus messages in and out. Omit the device to list events across the account.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listEventsIn) (*mcp.CallToolResult, any, error) {
		devicePK, err := optionalDeviceID(ctx, backend, in.ID, in.ProductID, in.DeviceID)
		if err != nil {
			return errResult(err), nil, nil
		}
		out, err := backend.ListEvents(ctx, devicePK, in.Severity, clampLimit(in.Limit))
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})

	type listLogsIn struct {
		ID        int64  `json:"id,omitempty" jsonschema:"device primary key (optional)"`
		ProductID string `json:"product_id,omitempty" jsonschema:"product_id, used with device_id (optional)"`
		DeviceID  string `json:"device_id,omitempty" jsonschema:"device_id, used with product_id (optional)"`
		Level     string `json:"level,omitempty" jsonschema:"minimum level: trace|debug|info|warn|crit (optional)"`
		Limit     int    `json:"limit,omitempty" jsonschema:"max rows, default 50, max 500"`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_logs",
		Description: "List device debug logs (sent by devices with logsEnabled desired attribute), newest first. Omit the device to list logs across the account.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listLogsIn) (*mcp.CallToolResult, any, error) {
		devicePK, err := optionalDeviceID(ctx, backend, in.ID, in.ProductID, in.DeviceID)
		if err != nil {
			return errResult(err), nil, nil
		}
		out, err := backend.ListLogs(ctx, devicePK, in.Level, clampLimit(in.Limit))
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})
}

// registerOTATools exposes firmware catalog and OTA job control.
func registerOTATools(s *mcp.Server, backend Backend) {
	type listFirmwareIn struct {
		ProductID string `json:"product_id,omitempty" jsonschema:"filter by product_id (optional)"`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_firmware",
		Description: "List registered firmware images (id, product_id, version, size, checksum). Use the id as firmware_id in start_ota.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listFirmwareIn) (*mcp.CallToolResult, any, error) {
		out, err := backend.ListFirmware(ctx, in.ProductID)
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})

	type startOTAIn struct {
		ID         int64  `json:"id,omitempty" jsonschema:"device primary key"`
		ProductID  string `json:"product_id,omitempty" jsonschema:"product_id when resolving by identity"`
		DeviceID   string `json:"device_id,omitempty" jsonschema:"device_id when resolving by identity"`
		FirmwareID int64  `json:"firmware_id" jsonschema:"firmware id from list_firmware"`
		Force      bool   `json:"force,omitempty" jsonschema:"start even if the device already runs this version"`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "start_ota",
		Description: "Start an OTA update job for a device with a registered firmware image. The device is updated when it is online; otherwise the job waits as pending. Requires write access.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in startOTAIn) (*mcp.CallToolResult, any, error) {
		if in.FirmwareID <= 0 {
			return errResult(fmt.Errorf("firmware_id required")), nil, nil
		}
		id, err := resolveDeviceID(ctx, backend, in.ID, in.ProductID, in.DeviceID)
		if err != nil {
			return errResult(err), nil, nil
		}
		out, err := backend.StartOTA(ctx, id, in.FirmwareID, in.Force)
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})

	type listOTAIn struct {
		ID        int64  `json:"id,omitempty" jsonschema:"device primary key (optional)"`
		ProductID string `json:"product_id,omitempty" jsonschema:"product_id, used with device_id (optional)"`
		DeviceID  string `json:"device_id,omitempty" jsonschema:"device_id, used with product_id (optional)"`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "list_ota_jobs",
		Description: "List OTA jobs with status and progress, newest first. Omit the device to list jobs across the account.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in listOTAIn) (*mcp.CallToolResult, any, error) {
		devicePK, err := optionalDeviceID(ctx, backend, in.ID, in.ProductID, in.DeviceID)
		if err != nil {
			return errResult(err), nil, nil
		}
		out, err := backend.ListOTAJobs(ctx, devicePK)
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})

	type cancelOTAIn struct {
		ID        int64  `json:"id,omitempty" jsonschema:"device primary key"`
		ProductID string `json:"product_id,omitempty" jsonschema:"product_id when resolving by identity"`
		DeviceID  string `json:"device_id,omitempty" jsonschema:"device_id when resolving by identity"`
		Module    string `json:"module,omitempty" jsonschema:"OTA module to cancel (optional, default main)"`
		Reason    string `json:"reason,omitempty" jsonschema:"reason recorded on the job"`
	}
	mcp.AddTool(s, &mcp.Tool{
		Name:        "cancel_ota",
		Description: "Cancel the active OTA job of a device. Requires write access.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in cancelOTAIn) (*mcp.CallToolResult, any, error) {
		id, err := resolveDeviceID(ctx, backend, in.ID, in.ProductID, in.DeviceID)
		if err != nil {
			return errResult(err), nil, nil
		}
		if err := backend.CancelOTA(ctx, id, in.Module, in.Reason); err != nil {
			return errResult(err), nil, nil
		}
		return textOK(map[string]any{"cancelled": true, "device_pk": id})
	})
}
