package audit

import (
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/abheek/goPLC/shared/config"
	_ "modernc.org/sqlite"
)

const timestampFormat = "2006-01-02 15:04:05.000"

type Entry struct {
	ID            int64  `json:"id"`
	Timestamp     string `json:"timestamp"`
	EventType     string `json:"event_type"`
	Source        string `json:"source"`
	Target        string `json:"target"`
	Operator      string `json:"operator,omitempty"`
	Endpoint      string `json:"endpoint,omitempty"`
	CorrelationID string `json:"correlation_id"`
	Data          string `json:"data,omitempty"`
	HTTPStatus    int    `json:"http_status,omitempty"`
	Success       bool   `json:"success"`
	Details       string `json:"details,omitempty"`
	EntryHash     string `json:"entry_hash"`
}

type Input struct {
	EventType, Source, Target string
	Operator, Endpoint        string
	CorrelationID             string
	Data                      interface{}
	HTTPStatus                int
	Success                   bool
	Details                   string
}

type Store struct {
	db  *sql.DB
	loc *time.Location
	mu  sync.Mutex
}

func Open(cfg config.AuditConfig) (*Store, error) {
	path := cfg.Database
	if path == "" {
		path = "data/ipc-audit.db"
	}
	if dir := filepath.Dir(path); dir != "." {
		if err := os.MkdirAll(dir, 0750); err != nil {
			return nil, err
		}
	}
	zone := cfg.Timezone
	if zone == "" {
		zone = "Asia/Singapore"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return nil, fmt.Errorf("load audit timezone: %w", err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, loc: loc}
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000;`); err != nil {
		db.Close()
		return nil, err
	}
	cols, err := schemaColumns(db)
	if err != nil {
		db.Close()
		return nil, err
	}
	if len(cols) == 0 {
		if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS audit_entries (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			timestamp TEXT NOT NULL,
			event_type TEXT NOT NULL,
			source TEXT NOT NULL,
			target TEXT NOT NULL,
			operator TEXT,
			endpoint TEXT,
			correlation_id TEXT NOT NULL,
			data TEXT,
			http_status INTEGER,
			success INTEGER NOT NULL,
			details TEXT,
			previous_hash TEXT NOT NULL,
			entry_hash TEXT NOT NULL,
			created_at TEXT NOT NULL
		);
		CREATE INDEX IF NOT EXISTS audit_timestamp_idx ON audit_entries(timestamp, id);
		CREATE INDEX IF NOT EXISTS audit_event_idx ON audit_entries(event_type);
		CREATE INDEX IF NOT EXISTS audit_target_idx ON audit_entries(target);`); err != nil {
			db.Close()
			return nil, err
		}
	} else if cols["request_data"] {
		if err := migrate(db); err != nil {
			db.Close()
			return nil, fmt.Errorf("audit migration: %w", err)
		}
	}
	return s, nil
}

func schemaColumns(db *sql.DB) (map[string]bool, error) {
	rows, err := db.Query(`SELECT name FROM pragma_table_info('audit_entries')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	cols := map[string]bool{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		cols[name] = true
	}
	return cols, rows.Err()
}

// migrate rebuilds a legacy audit_entries table (direction/plc_id/request_data/
// response_data/deleted_*) into the source/target/data layout and recomputes
// the SHA-256 chain over the migrated rows.
func migrate(db *sql.DB) error {
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	if _, err := tx.Exec(`CREATE TABLE audit_entries_new (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL,
		event_type TEXT NOT NULL,
		source TEXT NOT NULL,
		target TEXT NOT NULL,
		operator TEXT,
		endpoint TEXT,
		correlation_id TEXT NOT NULL,
		data TEXT,
		http_status INTEGER,
		success INTEGER NOT NULL,
		details TEXT,
		previous_hash TEXT NOT NULL,
		entry_hash TEXT NOT NULL,
		created_at TEXT NOT NULL
	)`); err != nil {
		return err
	}

	plcLabel := `CASE WHEN COALESCE(plc_id,'')='' THEN 'PLC' ELSE 'PLC ' || replace(plc_id,'plc.','') END`
	if _, err := tx.Exec(`INSERT INTO audit_entries_new
		(id,timestamp,event_type,source,target,operator,endpoint,correlation_id,data,http_status,success,details,previous_hash,entry_hash,created_at)
		SELECT id, timestamp, event_type,
			CASE event_type
				WHEN 'PLC_REQUEST' THEN `+plcLabel+`
				WHEN 'PLC_RESPONSE' THEN 'IPC'
				WHEN 'M2_ACK_COMPLETION' THEN 'PLC M2'
				WHEN 'LOFTWARE_REQUEST' THEN 'IPC'
				WHEN 'LOFTWARE_RESPONSE' THEN 'LOFTWARE'
				ELSE source
			END,
			CASE event_type
				WHEN 'PLC_REQUEST' THEN 'IPC'
				WHEN 'PLC_RESPONSE' THEN `+plcLabel+`
				WHEN 'M2_ACK_COMPLETION' THEN 'IPC'
				WHEN 'LOFTWARE_REQUEST' THEN 'LOFTWARE'
				WHEN 'LOFTWARE_RESPONSE' THEN 'IPC'
				ELSE 'IPC'
			END,
			operator, endpoint, correlation_id,
			CASE event_type
				WHEN 'PLC_REQUEST' THEN request_data
				WHEN 'LOFTWARE_REQUEST' THEN request_data
				WHEN 'M2_ACK_COMPLETION' THEN request_data
				WHEN 'PLC_RESPONSE' THEN response_data
				WHEN 'LOFTWARE_RESPONSE' THEN response_data
				ELSE COALESCE(NULLIF(request_data,''), response_data)
			END,
			http_status, success, details, '', '', created_at
		FROM audit_entries ORDER BY id`); err != nil {
		return err
	}

	rows, err := tx.Query(`SELECT id, timestamp, event_type, source, target, COALESCE(operator,''), COALESCE(endpoint,''), correlation_id, COALESCE(data,''), COALESCE(http_status,0), success, COALESCE(details,'') FROM audit_entries_new ORDER BY id`)
	if err != nil {
		return err
	}
	var prev string
	for rows.Next() {
		var e struct {
			id              int64
			timestamp       string
			eventType       string
			source          string
			target          string
			operator        string
			endpoint        string
			correlation     string
			data            string
			httpStatus      int
			success         int
			details         string
		}
		if err := rows.Scan(&e.id, &e.timestamp, &e.eventType, &e.source, &e.target, &e.operator, &e.endpoint, &e.correlation, &e.data, &e.httpStatus, &e.success, &e.details); err != nil {
			rows.Close()
			return err
		}
		material := strings.Join([]string{e.timestamp, e.eventType, e.source, e.target, e.operator, e.endpoint, e.correlation, e.data, fmt.Sprint(e.httpStatus), fmt.Sprint(e.success != 0), e.details, prev}, "|")
		h := sha256.Sum256([]byte(material))
		hash := hex.EncodeToString(h[:])
		if _, err := tx.Exec(`UPDATE audit_entries_new SET previous_hash=?, entry_hash=? WHERE id=?`, prev, hash, e.id); err != nil {
			rows.Close()
			return err
		}
		prev = hash
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	if _, err := tx.Exec(`DROP TABLE audit_entries`); err != nil {
		return err
	}
	if _, err := tx.Exec(`ALTER TABLE audit_entries_new RENAME TO audit_entries`); err != nil {
		return err
	}
	for _, idx := range []string{
		`CREATE INDEX audit_timestamp_idx ON audit_entries(timestamp, id)`,
		`CREATE INDEX audit_event_idx ON audit_entries(event_type)`,
		`CREATE INDEX audit_target_idx ON audit_entries(target)`,
	} {
		if _, err := tx.Exec(idx); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Record(in Input) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	data := marshalRedacted(in.Data)
	now := time.Now().In(s.loc)
	ts := now.Format(timestampFormat)
	created := now.Format(time.RFC3339Nano)
	var prev string
	_ = s.db.QueryRow(`SELECT entry_hash FROM audit_entries ORDER BY id DESC LIMIT 1`).Scan(&prev)
	correlation := in.CorrelationID
	if correlation == "" {
		correlation = fmt.Sprintf("audit-%d", now.UnixNano())
	}
	material := strings.Join([]string{ts, in.EventType, in.Source, in.Target, in.Operator, in.Endpoint, correlation, data, fmt.Sprint(in.HTTPStatus), fmt.Sprint(in.Success), in.Details, prev}, "|")
	h := sha256.Sum256([]byte(material))
	hash := hex.EncodeToString(h[:])
	result, err := s.db.Exec(`INSERT INTO audit_entries
		(timestamp,event_type,source,target,operator,endpoint,correlation_id,data,http_status,success,details,previous_hash,entry_hash,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, ts, in.EventType, in.Source, in.Target, in.Operator, in.Endpoint, correlation, data, in.HTTPStatus, in.Success, in.Details, prev, hash, created)
	if err != nil {
		return Entry{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Entry{}, err
	}
	return Entry{ID: id, Timestamp: ts, EventType: in.EventType, Source: in.Source, Target: in.Target, Operator: in.Operator, Endpoint: in.Endpoint, CorrelationID: correlation, Data: data, HTTPStatus: in.HTTPStatus, Success: in.Success, Details: in.Details, EntryHash: hash}, nil
}

func (s *Store) List(beforeID int64, limit int, from, to, eventType, target string) ([]Entry, bool, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	args := []interface{}{}
	where := []string{}
	if beforeID > 0 {
		where = append(where, "id < ?")
		args = append(args, beforeID)
	}
	if from != "" {
		where = append(where, "timestamp >= ?")
		args = append(args, from+" 00:00:00.000")
	}
	if to != "" {
		where = append(where, "timestamp <= ?")
		args = append(args, to+" 23:59:59.999")
	}
	if eventType != "" {
		where = append(where, "event_type = ?")
		args = append(args, eventType)
	}
	if target != "" {
		where = append(where, "target = ?")
		args = append(args, target)
	}
	whereSQL := ""
	if len(where) > 0 {
		whereSQL = " WHERE " + strings.Join(where, " AND ")
	}
	args = append(args, limit+1)
	rows, err := s.db.Query(`SELECT id,timestamp,event_type,source,target,COALESCE(operator,''),COALESCE(endpoint,''),correlation_id,COALESCE(data,''),COALESCE(http_status,0),success,COALESCE(details,''),entry_hash FROM audit_entries`+whereSQL+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	entries := []Entry{}
	for rows.Next() {
		var e Entry
		var success int
		if err := rows.Scan(&e.ID, &e.Timestamp, &e.EventType, &e.Source, &e.Target, &e.Operator, &e.Endpoint, &e.CorrelationID, &e.Data, &e.HTTPStatus, &success, &e.Details, &e.EntryHash); err != nil {
			return nil, false, err
		}
		e.Success = success != 0
		entries = append(entries, e)
	}
	more := len(entries) > limit
	if more {
		entries = entries[:limit]
	}
	return entries, more, rows.Err()
}

func marshalRedacted(v interface{}) string {
	if v == nil {
		return ""
	}
	var data []byte
	switch value := v.(type) {
	case []byte:
		data = value
	case string:
		data = []byte(value)
	default:
		data, _ = json.Marshal(value)
	}
	var object interface{}
	if json.Unmarshal(data, &object) != nil {
		return string(data)
	}
	redact(object)
	data, _ = json.Marshal(object)
	return string(data)
}

func redact(v interface{}) {
	switch value := v.(type) {
	case map[string]interface{}:
		for key, item := range value {
			if strings.EqualFold(key, "password") || strings.EqualFold(key, "pswd") || strings.EqualFold(key, "authorization") {
				value[key] = "[REDACTED]"
			} else {
				redact(item)
			}
		}
	case []interface{}:
		for _, item := range value {
			redact(item)
		}
	}
}
