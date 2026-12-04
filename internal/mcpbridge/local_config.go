package mcpbridge

import (
	"context"

	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/services"
)

// audit records MCP writes in the audit log, attributed to the calling user when known.
func (l *Local) audit(action, entityType, entityID string, detail any) {
	var uid *int64
	if l.UserID > 0 {
		id := l.UserID
		uid = &id
	}
	l.Plat.Audit(l.AccountID, uid, "mcp", action, entityType, entityID, detail)
}

func (l *Local) CreateDevice(_ context.Context, in services.DeviceInput) (any, error) {
	if err := l.requireWrite(); err != nil {
		return nil, err
	}
	d, creds, err := l.Plat.CreateDevice(l.AccountID, in)
	if err != nil {
		return nil, err
	}
	l.audit("create", "device", d.ProductID+"."+d.DeviceID, map[string]any{"id": d.ID})
	return map[string]any{"device": d, "credentials": creds}, nil
}

func (l *Local) UpdateDevice(_ context.Context, id int64, u DeviceUpdate) (any, error) {
	if err := l.requireWrite(); err != nil {
		return nil, err
	}
	cur, err := l.device(id)
	if err != nil {
		return nil, err
	}
	autoOTA := cur.AutoOTA
	if u.AutoOTA != nil {
		autoOTA = *u.AutoOTA
	}
	collectLogs := cur.CollectLogs
	if u.CollectLogs != nil {
		collectLogs = *u.CollectLogs
	}
	logLevel := cur.LogLevel
	if u.LogLevel != nil {
		logLevel = *u.LogLevel
	}
	in := services.DeviceInput{
		Name:        cur.Name,
		Description: cur.Description,
		Tags:        cur.Tags,
		TopicStyle:  cur.TopicStyle,
		AutoOTA:     &autoOTA,
		CollectLogs: &collectLogs,
		LogLevel:    &logLevel,
	}
	if u.Name != nil {
		in.Name = *u.Name
	}
	if u.Description != nil {
		in.Description = *u.Description
	}
	if u.Tags != nil {
		in.Tags = u.Tags
	}
	if u.TopicStyle != nil {
		in.TopicStyle = *u.TopicStyle
	}
	if u.AlinkSecret != nil {
		in.AlinkSecret = *u.AlinkSecret
	}
	d, err := l.Plat.UpdateDevice(id, in)
	if err != nil {
		return nil, err
	}
	l.audit("update", "device", d.ProductID+"."+d.DeviceID, map[string]any{"id": d.ID})
	return d, nil
}

func (l *Local) DeleteDevice(_ context.Context, id int64) error {
	if err := l.requireWrite(); err != nil {
		return err
	}
	d, err := l.device(id)
	if err != nil {
		return err
	}
	if err := l.Plat.DeleteDevice(id); err != nil {
		return err
	}
	l.audit("delete", "device", d.ProductID+"."+d.DeviceID, map[string]any{"id": id})
	return nil
}

func (l *Local) SetDeviceEnabled(_ context.Context, id int64, enabled bool) error {
	if err := l.requireWrite(); err != nil {
		return err
	}
	d, err := l.device(id)
	if err != nil {
		return err
	}
	action := "disable"
	if enabled {
		action = "enable"
	}
	if err := l.Plat.SetDeviceEnabled(id, enabled); err != nil {
		return err
	}
	l.audit(action, "device", d.ProductID+"."+d.DeviceID, map[string]any{"id": id})
	return nil
}

func (l *Local) RotateDeviceToken(_ context.Context, id int64, dtlsPSK bool) (any, error) {
	if err := l.requireWrite(); err != nil {
		return nil, err
	}
	d, err := l.device(id)
	if err != nil {
		return nil, err
	}
	creds, err := l.Plat.RotateDeviceTokenWithDTLSPSK(id, dtlsPSK)
	if err != nil {
		return nil, err
	}
	l.audit("rotate_token", "device", d.ProductID+"."+d.DeviceID, map[string]any{"id": id, "dtls_psk": dtlsPSK})
	return creds, nil
}

func (l *Local) product(id int64) (*models.Product, error) {
	p, err := l.Plat.GetProductScoped(l.AccountID, id)
	if err != nil {
		return nil, errNotFound
	}
	return p, nil
}

func (l *Local) CreateProduct(_ context.Context, in services.ProductInput) (any, error) {
	if err := l.requireWrite(); err != nil {
		return nil, err
	}
	pr, err := l.Plat.CreateProduct(l.AccountID, in)
	if err != nil {
		return nil, err
	}
	l.audit("create", "product", pr.ProductID, map[string]any{"id": pr.ID})
	return pr, nil
}

func (l *Local) UpdateProduct(_ context.Context, id int64, u ProductUpdate) (any, error) {
	if err := l.requireWrite(); err != nil {
		return nil, err
	}
	cur, err := l.product(id)
	if err != nil {
		return nil, err
	}
	// UpdateProduct treats Description as a full replacement; keep the stored value when not provided.
	in := services.ProductInput{Description: cur.Description}
	if u.Name != nil {
		in.Name = *u.Name
	}
	if u.Description != nil {
		in.Description = *u.Description
	}
	if u.TopicStyleDefault != nil {
		in.TopicStyleDefault = *u.TopicStyleDefault
	}
	if u.AutoOTA != nil {
		v := *u.AutoOTA
		in.AutoOTA = &v
		in.SetAutoOTA = true
	}
	if u.Methods != nil {
		in.Methods = u.Methods
		in.SetMethods = true
	}
	if u.Metrics != nil {
		in.Metrics = u.Metrics
		in.SetMetrics = true
	}
	if u.Attributes != nil {
		in.Attributes = u.Attributes
		in.SetAttributes = true
	}
	pr, err := l.Plat.UpdateProduct(id, in)
	if err != nil {
		return nil, err
	}
	l.audit("update", "product", pr.ProductID, map[string]any{"id": pr.ID})
	return pr, nil
}

func (l *Local) DeleteProduct(_ context.Context, id int64) error {
	if err := l.requireWrite(); err != nil {
		return err
	}
	pr, err := l.product(id)
	if err != nil {
		return err
	}
	if err := l.Plat.DeleteProduct(id); err != nil {
		return err
	}
	l.audit("delete", "product", pr.ProductID, map[string]any{"id": id})
	return nil
}
