package mcpbridge

import (
	"context"
	"fmt"

	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/services"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type deviceRefIn struct {
	ID        int64  `json:"id,omitempty" jsonschema:"platform device primary key"`
	ProductID string `json:"product_id,omitempty" jsonschema:"product_id when resolving by identity"`
	DeviceID  string `json:"device_id,omitempty" jsonschema:"device_id when resolving by identity"`
}

type rotateDeviceIn struct {
	ID        int64  `json:"id,omitempty" jsonschema:"platform device primary key"`
	ProductID string `json:"product_id,omitempty" jsonschema:"product_id when resolving by identity"`
	DeviceID  string `json:"device_id,omitempty" jsonschema:"device_id when resolving by identity"`
	DTLSPSK   bool   `json:"dtls_psk,omitempty" jsonschema:"issue a separate DTLS-PSK key for the device (embed firmware); kept on for later rotations"`
}

type productRefIn struct {
	ID int64 `json:"id" jsonschema:"product primary key"`
}

type createDeviceIn struct {
	ProductID   string   `json:"product_id" jsonschema:"existing product_id in this account"`
	DeviceID    string   `json:"device_id" jsonschema:"unique device_id within the product"`
	Name        string   `json:"name,omitempty"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	TopicStyle  string   `json:"topic_style,omitempty" jsonschema:"short|alink|thingsboard (default: product topic_style_default)"`
	AlinkSecret string   `json:"alink_secret,omitempty" jsonschema:"required for alink topic style"`
	AutoOTA     *bool    `json:"auto_ota,omitempty"`
	CollectLogs *bool    `json:"collect_logs,omitempty" jsonschema:"collect device logs (debug, off by default)"`
	LogLevel    *string  `json:"log_level,omitempty" jsonschema:"optional log level: trace|debug|info|warn|crit"`
}

type updateDeviceIn struct {
	ID          int64    `json:"id,omitempty" jsonschema:"platform device primary key"`
	ProductID   string   `json:"product_id,omitempty" jsonschema:"product_id when resolving by identity"`
	DeviceID    string   `json:"device_id,omitempty" jsonschema:"device_id when resolving by identity"`
	Name        string   `json:"name,omitempty" jsonschema:"leave empty to keep"`
	Description *string  `json:"description,omitempty" jsonschema:"omit to keep; empty string clears"`
	Tags        []string `json:"tags,omitempty" jsonschema:"omit to keep; [] clears"`
	TopicStyle  string   `json:"topic_style,omitempty"`
	AlinkSecret string   `json:"alink_secret,omitempty"`
	AutoOTA     *bool    `json:"auto_ota,omitempty"`
	CollectLogs *bool    `json:"collect_logs,omitempty" jsonschema:"collect device logs (debug)"`
	LogLevel    *string  `json:"log_level,omitempty" jsonschema:"optional log level: trace|debug|info|warn|crit (empty clears)"`
}

type setDeviceEnabledIn struct {
	ID        int64  `json:"id,omitempty" jsonschema:"platform device primary key"`
	ProductID string `json:"product_id,omitempty" jsonschema:"product_id when resolving by identity"`
	DeviceID  string `json:"device_id,omitempty" jsonschema:"device_id when resolving by identity"`
	Enabled   bool   `json:"enabled"`
}

type createProductIn struct {
	ProductID         string                    `json:"product_id,omitempty" jsonschema:"slug; derived from name when empty"`
	Name              string                    `json:"name"`
	Description       string                    `json:"description,omitempty"`
	TopicStyleDefault string                    `json:"topic_style_default,omitempty" jsonschema:"short|alink|thingsboard"`
	Methods           []models.ProductMethod    `json:"methods,omitempty" jsonschema:"RPC methods; defaults are merged in when omitted"`
	Metrics           []models.ProductMetric    `json:"metrics,omitempty"`
	Attributes        []models.ProductAttribute `json:"attributes,omitempty"`
}

type updateProductIn struct {
	ID                int64                     `json:"id" jsonschema:"product primary key"`
	Name              string                    `json:"name,omitempty" jsonschema:"leave empty to keep"`
	Description       *string                   `json:"description,omitempty" jsonschema:"omit to keep; empty string clears"`
	TopicStyleDefault string                    `json:"topic_style_default,omitempty"`
	AutoOTA           *bool                     `json:"auto_ota,omitempty"`
	Methods           []models.ProductMethod    `json:"methods,omitempty" jsonschema:"omit to keep; [] clears"`
	Metrics           []models.ProductMetric    `json:"metrics,omitempty" jsonschema:"omit to keep; [] clears"`
	Attributes        []models.ProductAttribute `json:"attributes,omitempty" jsonschema:"omit to keep; [] clears"`
}

func optString(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// registerConfigTools adds device and product management tools. Writes require
// operator or admin role; every call is scoped to the active account.
func registerConfigTools(s *mcp.Server, backend Backend) {
	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_device",
		Description: "Register a new device in a product. Returns the device and its credentials; the access token / device secret is shown only in this response.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createDeviceIn) (*mcp.CallToolResult, any, error) {
		out, err := backend.CreateDevice(ctx, services.DeviceInput{
			ProductID:   in.ProductID,
			DeviceID:    in.DeviceID,
			Name:        in.Name,
			Description: in.Description,
			Tags:        in.Tags,
			TopicStyle:  in.TopicStyle,
			AlinkSecret: in.AlinkSecret,
			AutoOTA:     in.AutoOTA,
			CollectLogs: in.CollectLogs,
			LogLevel:    in.LogLevel,
		})
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_device",
		Description: "Update device metadata (name, description, tags, topic style, alink secret, auto OTA). Omitted fields keep their current value.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in updateDeviceIn) (*mcp.CallToolResult, any, error) {
		id, err := resolveDeviceID(ctx, backend, in.ID, in.ProductID, in.DeviceID)
		if err != nil {
			return errResult(err), nil, nil
		}
		out, err := backend.UpdateDevice(ctx, id, DeviceUpdate{
			Name:        optString(in.Name),
			Description: in.Description,
			Tags:        in.Tags,
			TopicStyle:  optString(in.TopicStyle),
			AlinkSecret: optString(in.AlinkSecret),
			AutoOTA:     in.AutoOTA,
			CollectLogs: in.CollectLogs,
			LogLevel:    in.LogLevel,
		})
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_device",
		Description: "Delete a device and its telemetry/attribute history. Irreversible.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in deviceRefIn) (*mcp.CallToolResult, any, error) {
		id, err := resolveDeviceID(ctx, backend, in.ID, in.ProductID, in.DeviceID)
		if err != nil {
			return errResult(err), nil, nil
		}
		if err := backend.DeleteDevice(ctx, id); err != nil {
			return errResult(err), nil, nil
		}
		return textOK(map[string]any{"deleted": true, "id": id})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "set_device_enabled",
		Description: "Enable or disable a device. A disabled device cannot connect to the broker.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in setDeviceEnabledIn) (*mcp.CallToolResult, any, error) {
		id, err := resolveDeviceID(ctx, backend, in.ID, in.ProductID, in.DeviceID)
		if err != nil {
			return errResult(err), nil, nil
		}
		if err := backend.SetDeviceEnabled(ctx, id, in.Enabled); err != nil {
			return errResult(err), nil, nil
		}
		return textOK(map[string]any{"id": id, "enabled": in.Enabled})
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "rotate_device_token",
		Description: "Issue new device credentials and revoke the old ones. The new token/secret is shown only in this response; the device must be reprovisioned. dtls_psk=true also issues a separate DTLS-PSK key (embed firmware) and keeps it for later rotations.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in rotateDeviceIn) (*mcp.CallToolResult, any, error) {
		id, err := resolveDeviceID(ctx, backend, in.ID, in.ProductID, in.DeviceID)
		if err != nil {
			return errResult(err), nil, nil
		}
		out, err := backend.RotateDeviceToken(ctx, id, in.DTLSPSK)
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "create_product",
		Description: "Create a product (device type) with optional RPC methods, metrics and attribute schema. Default ESP methods and metrics are merged in when omitted.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in createProductIn) (*mcp.CallToolResult, any, error) {
		out, err := backend.CreateProduct(ctx, services.ProductInput{
			ProductID:         in.ProductID,
			Name:              in.Name,
			Description:       in.Description,
			TopicStyleDefault: in.TopicStyleDefault,
			Methods:           in.Methods,
			Metrics:           in.Metrics,
			Attributes:        in.Attributes,
		})
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "update_product",
		Description: "Update a product's name, description, topic style, auto OTA and/or its methods, metrics and attributes. Omitted fields keep their current value.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in updateProductIn) (*mcp.CallToolResult, any, error) {
		if in.ID <= 0 {
			return errResult(fmt.Errorf("id required")), nil, nil
		}
		out, err := backend.UpdateProduct(ctx, in.ID, ProductUpdate{
			Name:              optString(in.Name),
			Description:       in.Description,
			TopicStyleDefault: optString(in.TopicStyleDefault),
			AutoOTA:           in.AutoOTA,
			Methods:           in.Methods,
			Metrics:           in.Metrics,
			Attributes:        in.Attributes,
		})
		if err != nil {
			return errResult(err), nil, nil
		}
		return textOK(out)
	})

	mcp.AddTool(s, &mcp.Tool{
		Name:        "delete_product",
		Description: "Delete a product. Fails while the product still has devices.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in productRefIn) (*mcp.CallToolResult, any, error) {
		if in.ID <= 0 {
			return errResult(fmt.Errorf("id required")), nil, nil
		}
		if err := backend.DeleteProduct(ctx, in.ID); err != nil {
			return errResult(err), nil, nil
		}
		return textOK(map[string]any{"deleted": true, "id": in.ID})
	})
}
