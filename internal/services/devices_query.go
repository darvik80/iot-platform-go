package services

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"cogitor-iot-platform/internal/db"
	"cogitor-iot-platform/internal/models"
	"cogitor-iot-platform/internal/protocol"
)

// DeviceQuery filters, sorts and pages the device list.
//
// Everything except Transport is evaluated in SQL, and sorting and paging
// happen in SQL too. Transport depends on live sessions held in memory, so
// when it is set the matching rows are filtered and paged in Go instead.
type DeviceQuery struct {
	AccountID int64
	ProductID string
	Status    string
	Search    string
	Tag       string
	// Transport is "mqtt", "coap" or "none" (no live session). Empty = any.
	Transport string
	// GroupID keeps only the members of this device group (manual or dynamic scope).
	// 0 = no filter. Membership is applied in SQL (indexed for tag/product groups).
	GroupID int64
	// StaleSecs keeps only devices not seen for at least this many seconds,
	// including devices that were never seen. 0 = no filter.
	StaleSecs int64
	// Sort is a key from deviceSortColumns; empty = most recently updated first.
	Sort string
	Desc bool
	// Limit <= 0 returns every match (the historical behaviour of the list API).
	Limit  int
	Offset int
}

// deviceSortColumns maps the public sort keys to SQL expressions. Only keys in
// this map are accepted, so the ORDER BY clause is never built from raw input.
var deviceSortColumns = map[string]string{
	"device_id":  "d.device_id",
	"name":       "d.name",
	"product":    "pr.product_id",
	"status":     "d.status",
	"fw_version": "d.fw_version",
	"last_seen":  "d.last_seen_at",
	"updated":    "d.updated_at",
}

// ValidDeviceSort reports whether key is empty or a supported sort column.
func ValidDeviceSort(key string) bool {
	if key == "" {
		return true
	}
	_, ok := deviceSortColumns[key]
	return ok
}

func (f DeviceQuery) orderBy() string {
	col, ok := deviceSortColumns[f.Sort]
	if !ok {
		return ` ORDER BY d.updated_at DESC, d.id DESC`
	}
	dir := "ASC"
	if f.Desc {
		dir = "DESC"
	}
	// NULLs sort first in ascending order so never-seen devices group together.
	return ` ORDER BY ` + col + ` IS NULL ` + dir + `, ` + col + ` ` + dir + `, d.id ` + dir
}

// QueryDevices returns one page of devices and the total number of devices
// matching the filter.
func (p *Platform) QueryDevices(f DeviceQuery) ([]models.Device, int, error) {
	var conds []string
	var args []any
	if f.AccountID > 0 {
		conds = append(conds, `pr.account_id=?`)
		args = append(args, f.AccountID)
	}
	if f.ProductID != "" {
		conds = append(conds, `pr.product_id=?`)
		args = append(args, f.ProductID)
	}
	if f.Status != "" {
		conds = append(conds, `d.status=?`)
		args = append(args, f.Status)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		like := "%" + escapeLike(s) + "%"
		conds = append(conds, `(d.device_id LIKE ? ESCAPE '\' OR d.name LIKE ? ESCAPE '\' OR pr.product_id LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like)
	}
	if tag := strings.TrimSpace(f.Tag); tag != "" {
		// Indexed membership — avoids scanning devices.tags JSON for every row.
		conds = append(conds, `EXISTS (SELECT 1 FROM device_tags t WHERE t.device_id=d.id AND t.account_id=? AND t.tag=?)`)
		args = append(args, f.AccountID, tag)
	}
	if f.GroupID > 0 {
		if err := p.appendGroupFilter(&conds, &args, f.AccountID, f.GroupID); err != nil {
			return nil, 0, err
		}
	}
	if f.StaleSecs > 0 {
		cutoff := db.NowMS() - f.StaleSecs*1000
		conds = append(conds, `(d.last_seen_at IS NULL OR d.last_seen_at < ?)`)
		args = append(args, cutoff)
	}
	where := ""
	if len(conds) > 0 {
		where = ` WHERE ` + strings.Join(conds, ` AND `)
	}

	// Transport depends on live sessions held in memory, so that filter pages in Go.
	if f.Transport != "" {
		return p.queryDevicesFiltered(f, deviceSelect+where+f.orderBy(), args)
	}

	var total int
	countQ := `SELECT COUNT(1) FROM devices d JOIN products pr ON pr.id = d.product_pk` + where
	if err := p.DB.QueryRow(countQ, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	q := deviceSelect + where + f.orderBy()
	pageArgs := append([]any{}, args...)
	if f.Limit > 0 {
		q += ` LIMIT ? OFFSET ?`
		pageArgs = append(pageArgs, f.Limit, max(f.Offset, 0))
	}
	list, err := p.queryDeviceRows(q, pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	p.annotateTransports(list)
	return list, total, nil
}

// appendGroupFilter pushes device-group membership into SQL so large tag/product
// groups stay index-backed and pageable instead of loading every member ID.
func (p *Platform) appendGroupFilter(conds *[]string, args *[]any, accountID, groupID int64) error {
	g, err := p.GetDeviceGroup(accountID, groupID)
	if err != nil {
		return err
	}
	switch g.ScopeType {
	case "manual":
		*conds = append(*conds, `EXISTS (SELECT 1 FROM device_group_members m WHERE m.group_id=? AND m.device_id=d.id)`)
		*args = append(*args, g.ID)
		return nil
	case "product", "tag":
		var filter struct {
			ProductID int64  `json:"product_id"`
			Tag       string `json:"tag"`
		}
		if err := json.Unmarshal([]byte(g.ScopeFilter), &filter); err != nil {
			return err
		}
		if g.ScopeType == "product" {
			if filter.ProductID <= 0 {
				*conds = append(*conds, `0`)
				return nil
			}
			*conds = append(*conds, `pr.id=?`)
			*args = append(*args, filter.ProductID)
			return nil
		}
		tag := strings.TrimSpace(filter.Tag)
		if tag == "" {
			*conds = append(*conds, `0`)
			return nil
		}
		*conds = append(*conds, `EXISTS (SELECT 1 FROM device_tags t WHERE t.device_id=d.id AND t.account_id=? AND t.tag=?)`)
		*args = append(*args, accountID, tag)
		return nil
	default:
		return fmt.Errorf("unknown group scope type: %s", g.ScopeType)
	}
}

// queryDevicesFiltered applies the in-memory transport filter to the SQL result,
// then pages the survivors.
func (p *Platform) queryDevicesFiltered(f DeviceQuery, q string, args []any) ([]models.Device, int, error) {
	all, err := p.queryDeviceRows(q, args...)
	if err != nil {
		return nil, 0, err
	}
	p.annotateTransports(all)
	matched := make([]models.Device, 0, len(all))
	for _, d := range all {
		if f.Transport != "" && !hasTransport(d, f.Transport) {
			continue
		}
		matched = append(matched, d)
	}
	// The SQL ORDER BY is not applied on this path; keep the same ordering in Go.
	if f.Sort != "" {
		sortDevicesInMemory(matched, f.Sort, f.Desc)
	}
	total := len(matched)
	if f.Limit <= 0 {
		return matched, total, nil
	}
	offset := max(f.Offset, 0)
	if offset >= total {
		return []models.Device{}, total, nil
	}
	return matched[offset:min(offset+f.Limit, total)], total, nil
}

func sortDevicesInMemory(list []models.Device, key string, desc bool) {
	less := func(a, b *models.Device) bool {
		switch key {
		case "device_id":
			return a.DeviceID < b.DeviceID
		case "name":
			return a.Name < b.Name
		case "product":
			return a.ProductID < b.ProductID
		case "status":
			return a.Status < b.Status
		case "fw_version":
			return a.FwVersion < b.FwVersion
		case "last_seen":
			return lessNullable(a.LastSeenAt, b.LastSeenAt)
		default: // "updated"
			return a.UpdatedAt < b.UpdatedAt
		}
	}
	sort.SliceStable(list, func(i, j int) bool {
		if desc {
			return less(&list[j], &list[i])
		}
		return less(&list[i], &list[j])
	})
}

// lessNullable orders NULL before any value, matching the SQL ordering.
func lessNullable(a, b *int64) bool {
	switch {
	case a == nil && b == nil:
		return false
	case a == nil:
		return true
	case b == nil:
		return false
	default:
		return *a < *b
	}
}

func (p *Platform) queryDeviceRows(q string, args ...any) ([]models.Device, error) {
	rows, err := p.DB.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []models.Device{}
	for rows.Next() {
		d, err := scanDevice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// annotateTransports fills Device.Transports ("mqtt", "coap") from one snapshot
// of the live sessions, so a page costs one pass over the sessions instead of
// one lookup per device.
func (p *Platform) annotateTransports(devs []models.Device) {
	if len(devs) == 0 {
		return
	}
	mqttClients := p.MQTTStatus().Clients
	coapClients := p.CoAPStatus().Clients
	coapByDevice := make(map[int64]bool, len(coapClients))
	for _, c := range coapClients {
		coapByDevice[c.DevicePK] = true
	}
	mqttByUser := make(map[string]bool, len(mqttClients)*2)
	for _, c := range mqttClients {
		if c.Username != "" {
			mqttByUser[c.Username] = true
		}
		if c.ClientID != "" {
			mqttByUser[c.ClientID] = true
		}
	}
	for i := range devs {
		d := &devs[i]
		var ts []string
		if mqttSessionMatches(d, mqttByUser, mqttClients) {
			ts = append(ts, "mqtt")
		}
		if coapByDevice[d.ID] {
			ts = append(ts, "coap")
		}
		d.Transports = ts
	}
}

// mqttSessionMatches mirrors DeviceConnectionInfo: the dialect's username, or
// the token prefix for ThingsBoard-style sessions that connect with the token.
func mqttSessionMatches(d *models.Device, byUser map[string]bool, clients []models.MQTTClient) bool {
	username := protocol.DialectFor(d.TopicStyle).CredsUsername(d.ProductID, d.DeviceID, "")
	if username != "" {
		return byUser[username]
	}
	if d.TokenPrefix == "" {
		return false
	}
	for _, c := range clients {
		if strings.HasPrefix(c.Username, d.TokenPrefix) {
			return true
		}
	}
	return false
}

func hasTransport(d models.Device, transport string) bool {
	if transport == "none" {
		return len(d.Transports) == 0
	}
	for _, t := range d.Transports {
		if t == transport {
			return true
		}
	}
	return false
}
