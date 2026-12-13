package models

import (
	"database/sql"
	"errors"
	"time"

	"lets.go/internal/seal"
)

type LoginEvent struct {
	ID        int64
	IP        string
	UserAgent string
	Success   bool
	Reason    string
	Created   time.Time
}

type AdminModel struct {
	DB *sql.DB
	// Sealer, when set, encrypts sensitive settings at rest (see
	// internal/seal). Legacy plaintext values keep working.
	Sealer *seal.Sealer
}

// sealedSettingKeys lists settings whose values are secrets.
var sealedSettingKeys = map[string]bool{
	"totp_secret":           true,
	"spotify_refresh_token": true,
}

// PruneLoginEvents deletes audit rows older than maxAge and reports how
// many were removed.
func (m *AdminModel) PruneLoginEvents(maxAge time.Duration) (int64, error) {
	res, err := m.DB.Exec(`DELETE FROM login_events WHERE created < UTC_TIMESTAMP() - INTERVAL ? SECOND`,
		int64(maxAge.Seconds()))
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (m *AdminModel) RecordLoginEvent(ip, userAgent string, success bool, reason string) error {
	if len(ip) > 64 {
		ip = ip[:64]
	}
	if len(userAgent) > 255 {
		userAgent = userAgent[:255]
	}
	if len(reason) > 64 {
		reason = reason[:64]
	}

	_, err := m.DB.Exec(`
		INSERT INTO login_events (ip, user_agent, success, reason, created)
		VALUES (?, ?, ?, ?, UTC_TIMESTAMP())`,
		ip, userAgent, success, reason)
	return err
}

func (m *AdminModel) RecentLoginEvents(limit int) ([]LoginEvent, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}

	rows, err := m.DB.Query(`
		SELECT id, ip, user_agent, success, reason, created
		FROM login_events
		ORDER BY id DESC
		LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var events []LoginEvent
	for rows.Next() {
		var e LoginEvent
		if err := rows.Scan(&e.ID, &e.IP, &e.UserAgent, &e.Success, &e.Reason, &e.Created); err != nil {
			return nil, err
		}
		events = append(events, e)
	}
	return events, rows.Err()
}

func (m *AdminModel) GetSetting(key string) (string, error) {
	var v string
	err := m.DB.QueryRow(`SELECT v FROM settings WHERE k = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if m.Sealer != nil && sealedSettingKeys[key] {
		return m.Sealer.Open(v)
	}
	return v, nil
}

func (m *AdminModel) SetSetting(key, val string) error {
	if m.Sealer != nil && sealedSettingKeys[key] && val != "" {
		sealed, err := m.Sealer.Seal(val)
		if err != nil {
			return err
		}
		val = sealed
	}
	_, err := m.DB.Exec(`
		INSERT INTO settings (k, v, updated) VALUES (?, ?, UTC_TIMESTAMP())
		ON DUPLICATE KEY UPDATE v = VALUES(v), updated = UTC_TIMESTAMP()`,
		key, val)
	return err
}

func (m *AdminModel) DeleteSetting(key string) error {
	_, err := m.DB.Exec(`DELETE FROM settings WHERE k = ?`, key)
	return err
}
