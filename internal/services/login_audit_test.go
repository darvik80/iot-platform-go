package services

import (
	"database/sql"
	"strings"
	"testing"

	"cogitor-iot-platform/internal/auth"
	"cogitor-iot-platform/internal/config"
	"cogitor-iot-platform/internal/db"
)

func TestRecordLoginAttemptAuditsFailedSignIns(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	hash, err := auth.HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	now := db.NowMS()
	res, err := p.DB.Exec(`INSERT INTO users(email, password_hash, role, login, display_name, email_verified, created_at, updated_at)
		VALUES('alice@example.com', ?, 'viewer', 'alice', 'Alice', 1, ?, ?)`, hash, now, now)
	if err != nil {
		t.Fatal(err)
	}
	uid, _ := res.LastInsertId()
	if _, err := p.DB.Exec(`INSERT INTO account_memberships(user_id, account_id, role, status, joined_at) VALUES(?, 1, 'viewer', 'active', ?)`, uid, now); err != nil {
		t.Fatal(err)
	}

	if _, _, err := p.Login("alice", "wrong-password"); err == nil {
		t.Fatal("wrong password must be rejected")
	}
	p.RecordLoginAttempt("login_failed", "alice", "invalid credentials", "10.0.0.7:5555")
	p.RecordLoginAttempt("login_failed", "nobody@example.com", "invalid credentials", "10.0.0.8:1234")
	p.RecordLoginAttempt("login_blocked", "alice", "rate limited", "10.0.0.7:5555")

	// A known user's attempt is attributed to the user's account and to the user.
	var accountID, userID sql.NullInt64
	var detail sql.NullString
	if err := p.DB.QueryRow(`SELECT account_id, user_id, detail_json FROM audit_log WHERE action='login_failed' AND entity_id='alice'`).
		Scan(&accountID, &userID, &detail); err != nil {
		t.Fatalf("known-user audit row: %v", err)
	}
	if accountID.Int64 != 1 || userID.Int64 != uid {
		t.Errorf("known user attempt: account=%v user=%v, want 1 and %d", accountID, userID, uid)
	}
	if !strings.Contains(detail.String, `"ip":"10.0.0.7:5555"`) || !strings.Contains(detail.String, `"reason":"invalid credentials"`) {
		t.Errorf("detail missing ip/reason: %s", detail.String)
	}

	// An unknown identity lands in the platform scope (account_id NULL).
	var unknownAccount sql.NullInt64
	if err := p.DB.QueryRow(`SELECT account_id FROM audit_log WHERE action='login_failed' AND entity_id='' AND detail_json LIKE '%nobody@example.com%'`).
		Scan(&unknownAccount); err != nil {
		t.Fatalf("unknown identity audit row: %v", err)
	}
	if unknownAccount.Valid {
		t.Errorf("unknown identity must not be attributed to an account, got %d", unknownAccount.Int64)
	}

	// Blocked attempts are recorded separately from wrong passwords.
	var blocked int
	_ = p.DB.QueryRow(`SELECT COUNT(1) FROM audit_log WHERE action='login_blocked' AND entity_id='alice'`).Scan(&blocked)
	if blocked != 1 {
		t.Errorf("login_blocked rows = %d, want 1", blocked)
	}

	// The password must never reach the audit trail.
	var leaked int
	_ = p.DB.QueryRow(`SELECT COUNT(1) FROM audit_log WHERE detail_json LIKE '%wrong-password%' OR detail_json LIKE '%correct-horse%'`).Scan(&leaked)
	if leaked != 0 {
		t.Error("password leaked into audit detail")
	}
}

func TestQueryAuditLogEmptyReturnsNonNilSlice(t *testing.T) {
	p := newTestPlatform(t, config.Config{})
	list, total, err := p.QueryAuditLog(AuditQuery{AccountID: 1, Action: "login_blocked"})
	if err != nil {
		t.Fatalf("QueryAuditLog: %v", err)
	}
	if total != 0 || len(list) != 0 {
		t.Fatalf("got total=%d len=%d, want 0", total, len(list))
	}
	if list == nil {
		t.Fatal("QueryAuditLog returned nil slice; JSON encoding would produce null instead of []")
	}
}

