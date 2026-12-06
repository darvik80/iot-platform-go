package services

import (
	"database/sql"
	"strings"
)

// AuditQuery filters and pages the audit log.
type AuditQuery struct {
	AccountID  int64  // 0 = no account filter (platform scope; platform admins only)
	Action     string // exact match
	EntityType string // exact match
	UserID     int64  // 0 = any user
	From, To   int64  // created_at bounds in ms; 0 = open
	Search     string // substring of detail_json, entity_id or user login
	Limit      int    // default 100, max 500
	Offset     int
}

// ListAuditLog returns the most recent audit entries for the given account,
// optionally filtered by action and/or entity_type.
func (p *Platform) ListAuditLog(accountID int64, action, entityType string, limit int) ([]AuditEntry, error) {
	out, _, err := p.QueryAuditLog(AuditQuery{AccountID: accountID, Action: action, EntityType: entityType, Limit: limit})
	return out, err
}

// QueryAuditLog returns one page of audit entries (newest first) and the total
// number of rows matching the filter, so callers can render pagination.
func (p *Platform) QueryAuditLog(f AuditQuery) ([]AuditEntry, int, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	var conds []string
	var args []any
	if f.AccountID > 0 {
		conds = append(conds, `a.account_id=?`)
		args = append(args, f.AccountID)
	}
	if f.Action != "" {
		conds = append(conds, `a.action=?`)
		args = append(args, f.Action)
	}
	if f.EntityType != "" {
		conds = append(conds, `a.entity_type=?`)
		args = append(args, f.EntityType)
	}
	if f.UserID > 0 {
		conds = append(conds, `a.user_id=?`)
		args = append(args, f.UserID)
	}
	if f.From > 0 {
		conds = append(conds, `a.created_at>=?`)
		args = append(args, f.From)
	}
	if f.To > 0 {
		conds = append(conds, `a.created_at<=?`)
		args = append(args, f.To)
	}
	if s := strings.TrimSpace(f.Search); s != "" {
		like := "%" + escapeLike(s) + "%"
		conds = append(conds, `(a.detail_json LIKE ? ESCAPE '\' OR a.entity_id LIKE ? ESCAPE '\' OR u.login LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like)
	}
	where := ""
	if len(conds) > 0 {
		where = ` WHERE ` + strings.Join(conds, ` AND `)
	}

	var total int
	if err := p.DB.QueryRow(`SELECT COUNT(1) FROM audit_log a LEFT JOIN users u ON u.id = a.user_id`+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	q := `SELECT a.id, a.user_id, COALESCE(u.login,'') AS user_login, a.actor_kind, a.action, a.entity_type, a.entity_id, a.detail_json, a.created_at
		FROM audit_log a LEFT JOIN users u ON u.id = a.user_id` + where +
		` ORDER BY a.created_at DESC, a.id DESC LIMIT ? OFFSET ?`
	pageArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := p.DB.Query(q, pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []AuditEntry{}
	for rows.Next() {
		var e AuditEntry
		var uid sql.NullInt64
		var dj sql.NullString
		if err := rows.Scan(&e.ID, &uid, &e.UserLogin, &e.ActorKind, &e.Action, &e.EntityType, &e.EntityID, &dj, &e.CreatedAt); err != nil {
			return nil, 0, err
		}
		if uid.Valid {
			e.UserID = &uid.Int64
		}
		if dj.Valid {
			s := dj.String
			e.DetailJSON = &s
		}
		out = append(out, e)
	}
	return out, total, rows.Err()
}

// escapeLike escapes LIKE wildcards so user input is matched literally.
func escapeLike(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return r.Replace(s)
}
