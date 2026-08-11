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
	Direction     string `json:"direction"`
	Source        string `json:"source"`
	PLCID         string `json:"plc_id,omitempty"`
	Operator      string `json:"operator,omitempty"`
	Endpoint      string `json:"endpoint,omitempty"`
	CorrelationID string `json:"correlation_id"`
	RequestData   string `json:"request_data,omitempty"`
	ResponseData  string `json:"response_data,omitempty"`
	HTTPStatus    int    `json:"http_status,omitempty"`
	Success       bool   `json:"success"`
	Details       string `json:"details,omitempty"`
	EntryHash     string `json:"entry_hash"`
	Deleted       bool   `json:"deleted"`
}

type Input struct {
	EventType, Direction, Source string
	PLCID, Operator, Endpoint    string
	CorrelationID                string
	RequestData, ResponseData    interface{}
	HTTPStatus                   int
	Success                      bool
	Details                      string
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
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS audit_entries (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL,
		event_type TEXT NOT NULL,
		direction TEXT NOT NULL,
		source TEXT NOT NULL,
		plc_id TEXT,
		operator TEXT,
		endpoint TEXT,
		correlation_id TEXT NOT NULL,
		request_data TEXT,
		response_data TEXT,
		http_status INTEGER,
		success INTEGER NOT NULL,
		details TEXT,
		previous_hash TEXT NOT NULL,
		entry_hash TEXT NOT NULL,
		deleted_at TEXT,
		deleted_by TEXT,
		delete_reason TEXT,
		created_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS audit_timestamp_idx ON audit_entries(timestamp, id);
	CREATE INDEX IF NOT EXISTS audit_event_idx ON audit_entries(event_type);
	CREATE INDEX IF NOT EXISTS audit_plc_idx ON audit_entries(plc_id);`); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Record(in Input) (Entry, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	request := marshalRedacted(in.RequestData)
	response := marshalRedacted(in.ResponseData)
	now := time.Now().In(s.loc)
	ts := now.Format(timestampFormat)
	created := now.Format(time.RFC3339Nano)
	var prev string
	_ = s.db.QueryRow(`SELECT entry_hash FROM audit_entries ORDER BY id DESC LIMIT 1`).Scan(&prev)
	correlation := in.CorrelationID
	if correlation == "" {
		correlation = fmt.Sprintf("audit-%d", now.UnixNano())
	}
	material := strings.Join([]string{ts, in.EventType, in.Direction, in.Source, in.PLCID, in.Operator, in.Endpoint, correlation, request, response, fmt.Sprint(in.HTTPStatus), fmt.Sprint(in.Success), in.Details, prev}, "|")
	h := sha256.Sum256([]byte(material))
	hash := hex.EncodeToString(h[:])
	result, err := s.db.Exec(`INSERT INTO audit_entries
		(timestamp,event_type,direction,source,plc_id,operator,endpoint,correlation_id,request_data,response_data,http_status,success,details,previous_hash,entry_hash,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, ts, in.EventType, in.Direction, in.Source, in.PLCID, in.Operator, in.Endpoint, correlation, request, response, in.HTTPStatus, in.Success, in.Details, prev, hash, created)
	if err != nil {
		return Entry{}, err
	}
	id, err := result.LastInsertId()
	if err != nil {
		return Entry{}, err
	}
	return Entry{ID: id, Timestamp: ts, EventType: in.EventType, Direction: in.Direction, Source: in.Source, PLCID: in.PLCID, Operator: in.Operator, Endpoint: in.Endpoint, CorrelationID: correlation, RequestData: request, ResponseData: response, HTTPStatus: in.HTTPStatus, Success: in.Success, Details: in.Details, EntryHash: hash}, nil
}

func (s *Store) List(beforeID int64, limit int, from, to, eventType, plcID string) ([]Entry, bool, error) {
	if limit <= 0 || limit > 500 {
		limit = 500
	}
	args := []interface{}{}
	where := []string{"deleted_at IS NULL"}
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
	if plcID != "" {
		where = append(where, "plc_id = ?")
		args = append(args, plcID)
	}
	args = append(args, limit+1)
	rows, err := s.db.Query(`SELECT id,timestamp,event_type,direction,source,COALESCE(plc_id,''),COALESCE(operator,''),COALESCE(endpoint,''),correlation_id,COALESCE(request_data,''),COALESCE(response_data,''),COALESCE(http_status,0),success,COALESCE(details,''),entry_hash FROM audit_entries WHERE `+strings.Join(where, " AND ")+` ORDER BY id DESC LIMIT ?`, args...)
	if err != nil {
		return nil, false, err
	}
	defer rows.Close()
	entries := []Entry{}
	for rows.Next() {
		var e Entry
		var success int
		if err := rows.Scan(&e.ID, &e.Timestamp, &e.EventType, &e.Direction, &e.Source, &e.PLCID, &e.Operator, &e.Endpoint, &e.CorrelationID, &e.RequestData, &e.ResponseData, &e.HTTPStatus, &success, &e.Details, &e.EntryHash); err != nil {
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

func (s *Store) SoftDelete(from, to, by, reason string) (int64, error) {
	if reason == "" {
		return 0, fmt.Errorf("deletion reason is required")
	}
	result, err := s.db.Exec(`UPDATE audit_entries SET deleted_at=?, deleted_by=?, delete_reason=? WHERE deleted_at IS NULL AND timestamp >= ? AND timestamp <= ?`, time.Now().In(s.loc).Format(timestampFormat), by, reason, from+" 00:00:00.000", to+" 23:59:59.999")
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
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
