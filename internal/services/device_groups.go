package services

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"cogitor-iot-platform/internal/models"
)

var (
	ErrGroupNotFound = errors.New("device group not found")
	ErrGroupInvalid  = errors.New("invalid device group")
)

func (p *Platform) ListDeviceGroups(accountID int64) ([]models.DeviceGroup, error) {
	if accountID <= 0 {
		return nil, ErrGroupNotFound
	}
	rows, err := p.DB.Query(`SELECT id, account_id, name, description, scope_type, scope_filter, created_at, updated_at FROM device_groups WHERE account_id=? ORDER BY name`, accountID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var groups []models.DeviceGroup
	for rows.Next() {
		var g models.DeviceGroup
		if err := rows.Scan(&g.ID, &g.AccountID, &g.Name, &g.Description, &g.ScopeType, &g.ScopeFilter, &g.CreatedAt, &g.UpdatedAt); err != nil {
			return nil, err
		}
		groups = append(groups, g)
	}
	if groups == nil {
		groups = []models.DeviceGroup{}
	}
	return groups, rows.Err()
}

func (p *Platform) GetDeviceGroup(accountID, groupID int64) (*models.DeviceGroup, error) {
	if accountID <= 0 || groupID <= 0 {
		return nil, ErrGroupNotFound
	}
	var g models.DeviceGroup
	err := p.DB.QueryRow(`SELECT id, account_id, name, description, scope_type, scope_filter, created_at, updated_at FROM device_groups WHERE id=? AND account_id=?`, groupID, accountID).Scan(&g.ID, &g.AccountID, &g.Name, &g.Description, &g.ScopeType, &g.ScopeFilter, &g.CreatedAt, &g.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrGroupNotFound
	}
	if err != nil {
		return nil, err
	}
	return &g, nil
}

func (p *Platform) SaveDeviceGroup(accountID, groupID int64, in models.DeviceGroupInput) (*models.DeviceGroup, error) {
	if accountID <= 0 {
		return nil, ErrGroupNotFound
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 100 {
		return nil, fmt.Errorf("%w: name must be 1-100 characters", ErrGroupInvalid)
	}
	if len(in.Description) > 500 {
		return nil, fmt.Errorf("%w: description too long", ErrGroupInvalid)
	}
	validScopes := map[string]bool{"manual": true, "product": true, "tag": true}
	if !validScopes[in.ScopeType] {
		return nil, fmt.Errorf("%w: scope_type must be manual, product, or tag", ErrGroupInvalid)
	}
	if in.ScopeFilter == "" {
		in.ScopeFilter = "{}"
	}
	var filter map[string]any
	if err := json.Unmarshal([]byte(in.ScopeFilter), &filter); err != nil {
		return nil, fmt.Errorf("%w: invalid scope_filter JSON", ErrGroupInvalid)
	}
	now := time.Now().Unix()
	if groupID <= 0 {
		res, err := p.DB.Exec(`INSERT INTO device_groups (account_id, name, description, scope_type, scope_filter, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			accountID, in.Name, in.Description, in.ScopeType, in.ScopeFilter, now, now)
		if err != nil {
			return nil, err
		}
		groupID, _ = res.LastInsertId()
	} else {
		var existing int64
		if err := p.DB.QueryRow(`SELECT id FROM device_groups WHERE id=? AND account_id=?`, groupID, accountID).Scan(&existing); err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return nil, ErrGroupNotFound
			}
			return nil, err
		}
		if _, err := p.DB.Exec(`UPDATE device_groups SET name=?, description=?, scope_type=?, scope_filter=?, updated_at=? WHERE id=?`,
			in.Name, in.Description, in.ScopeType, in.ScopeFilter, now, groupID); err != nil {
			return nil, err
		}
	}
	return p.GetDeviceGroup(accountID, groupID)
}

func (p *Platform) DeleteDeviceGroup(accountID, groupID int64) error {
	if accountID <= 0 || groupID <= 0 {
		return ErrGroupNotFound
	}
	res, err := p.DB.Exec(`DELETE FROM device_groups WHERE id=? AND account_id=?`, groupID, accountID)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrGroupNotFound
	}
	return nil
}

func (p *Platform) GetDeviceGroupMembers(accountID, groupID int64) ([]int64, error) {
	g, err := p.GetDeviceGroup(accountID, groupID)
	if err != nil {
		return nil, err
	}
	if g.ScopeType != "manual" {
		return p.resolveGroupScope(accountID, g)
	}
	rows, err := p.DB.Query(`SELECT device_id FROM device_group_members WHERE group_id=? ORDER BY device_id`, groupID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if ids == nil {
		ids = []int64{}
	}
	return ids, rows.Err()
}

// resolveGroupScope returns the device IDs of a product- or tag-scoped group,
// restricted to the group's account. Values come from the group's scope_filter.
func (p *Platform) resolveGroupScope(accountID int64, g *models.DeviceGroup) ([]int64, error) {
	var filter struct {
		ProductID int64  `json:"product_id"`
		Tag       string `json:"tag"`
	}
	if err := json.Unmarshal([]byte(g.ScopeFilter), &filter); err != nil {
		return nil, fmt.Errorf("%w: invalid scope_filter JSON", ErrGroupInvalid)
	}
	var rows *sql.Rows
	var err error
	switch g.ScopeType {
	case "product":
		if filter.ProductID <= 0 {
			return []int64{}, nil
		}
		rows, err = p.DB.Query(`SELECT d.id FROM devices d JOIN products pr ON pr.id=d.product_pk WHERE pr.id=? AND pr.account_id=? ORDER BY d.id`, filter.ProductID, accountID)
	case "tag":
		tag := strings.TrimSpace(filter.Tag)
		if tag == "" {
			return []int64{}, nil
		}
		rows, err = p.DB.Query(`SELECT device_id FROM device_tags WHERE account_id=? AND tag=? ORDER BY device_id`, accountID, tag)
	default:
		return nil, fmt.Errorf("unknown scope type: %s", g.ScopeType)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

func (p *Platform) SetDeviceGroupMembers(accountID, groupID int64, deviceIDs []int64) error {
	g, err := p.GetDeviceGroup(accountID, groupID)
	if err != nil {
		return err
	}
	if g.ScopeType != "manual" {
		return fmt.Errorf("%w: cannot set members for non-manual group", ErrGroupInvalid)
	}
	tx, err := p.DB.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM device_group_members WHERE group_id=?`, groupID); err != nil {
		return err
	}
	for _, deviceID := range deviceIDs {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM devices d JOIN products pr ON pr.id=d.product_pk WHERE d.id=? AND pr.account_id=?`, deviceID, accountID).Scan(&count); err != nil {
			return err
		}
		if count == 0 {
			return fmt.Errorf("%w: device %d not found in account", ErrGroupInvalid, deviceID)
		}
		if _, err := tx.Exec(`INSERT INTO device_group_members (group_id, device_id) VALUES (?, ?)`, groupID, deviceID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// ResolveScope returns the device primary keys covered by scope, restricted to accountID.
// Tag and product scopes use the same membership rules as device groups; group scopes
// include manual members and dynamic product/tag groups. Unbounded — prefer
// ResolveScopeCapped for monitoring paths that must not fan out without a limit.
func (p *Platform) ResolveScope(accountID int64, scope models.Scope) ([]int64, error) {
	return p.resolveScope(accountID, scope, 0)
}

// ResolveScopeCapped is ResolveScope with a hard upper bound. When the match set
// exceeds limit it returns an error instead of a truncated list.
func (p *Platform) ResolveScopeCapped(accountID int64, scope models.Scope, limit int) ([]int64, error) {
	if limit <= 0 {
		return nil, fmt.Errorf("invalid scope limit")
	}
	return p.resolveScope(accountID, scope, limit)
}

func (p *Platform) resolveScope(accountID int64, scope models.Scope, limit int) ([]int64, error) {
	if accountID <= 0 {
		return nil, fmt.Errorf("invalid account")
	}
	fetchLimit := 0
	if limit > 0 {
		fetchLimit = limit + 1 // one extra row detects overflow without a COUNT(*)
	}
	switch scope.Type {
	case models.ScopeDevice:
		if scope.DeviceID <= 0 {
			return nil, fmt.Errorf("invalid device_id")
		}
		var owned int
		if err := p.DB.QueryRow(`SELECT COUNT(*) FROM devices d JOIN products pr ON pr.id=d.product_pk WHERE d.id=? AND pr.account_id=?`, scope.DeviceID, accountID).Scan(&owned); err != nil {
			return nil, err
		}
		if owned != 1 {
			return nil, fmt.Errorf("device does not belong to account")
		}
		return []int64{scope.DeviceID}, nil
	case models.ScopeGroup:
		if scope.GroupID <= 0 {
			return nil, fmt.Errorf("invalid group_id")
		}
		ids, err := p.GetDeviceGroupMembers(accountID, scope.GroupID)
		if err != nil {
			return nil, err
		}
		return capScopeIDs(ids, limit)
	case models.ScopeProduct:
		if scope.ProductID <= 0 {
			return nil, fmt.Errorf("invalid product_id")
		}
		q := `SELECT d.id FROM devices d JOIN products pr ON pr.id=d.product_pk WHERE pr.id=? AND pr.account_id=? ORDER BY d.id`
		args := []any{scope.ProductID, accountID}
		if fetchLimit > 0 {
			q += ` LIMIT ?`
			args = append(args, fetchLimit)
		}
		return p.queryScopeIDs(q, args, limit)
	case models.ScopeTag:
		tag := strings.TrimSpace(scope.Tag)
		if tag == "" {
			return nil, fmt.Errorf("invalid tag")
		}
		q := `SELECT device_id FROM device_tags WHERE account_id=? AND tag=? ORDER BY device_id`
		args := []any{accountID, tag}
		if fetchLimit > 0 {
			q += ` LIMIT ?`
			args = append(args, fetchLimit)
		}
		return p.queryScopeIDs(q, args, limit)
	default:
		return nil, fmt.Errorf("unknown scope type: %s", scope.Type)
	}
}

func (p *Platform) queryScopeIDs(q string, args []any, limit int) ([]int64, error) {
	rows, err := p.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return capScopeIDs(ids, limit)
}

func capScopeIDs(ids []int64, limit int) ([]int64, error) {
	if limit > 0 && len(ids) > limit {
		return nil, fmt.Errorf("scope matches more than %d devices", limit)
	}
	return ids, nil
}
