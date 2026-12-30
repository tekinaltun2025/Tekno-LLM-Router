package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/tekinaltun/llm-router/internal/core"
	_ "modernc.org/sqlite"
)

type Store struct {
	db *sql.DB
}

const schema = `
CREATE TABLE IF NOT EXISTS requests (
 id TEXT PRIMARY KEY,
 ts INTEGER NOT NULL,
 session_id TEXT NOT NULL DEFAULT '',
 person_id TEXT NOT NULL DEFAULT '',
 person_name TEXT NOT NULL DEFAULT '',
 app_id TEXT NOT NULL DEFAULT '',
 source TEXT NOT NULL DEFAULT '',
 inbound_format TEXT NOT NULL DEFAULT '',
 task TEXT NOT NULL DEFAULT '',
 tier TEXT NOT NULL DEFAULT '',
 effort TEXT NOT NULL DEFAULT '',
 provider TEXT NOT NULL DEFAULT '',
 model TEXT NOT NULL DEFAULT '',
 upstream_model TEXT NOT NULL DEFAULT '',
 server TEXT NOT NULL DEFAULT '',
 rule TEXT NOT NULL DEFAULT '',
 reason TEXT NOT NULL DEFAULT '',
 manual INTEGER NOT NULL DEFAULT 0,
 status TEXT NOT NULL DEFAULT '',
 http_status INTEGER NOT NULL DEFAULT 0,
 input_tokens INTEGER NOT NULL DEFAULT 0,
 output_tokens INTEGER NOT NULL DEFAULT 0,
 cache_write_tokens INTEGER NOT NULL DEFAULT 0,
 cache_read_tokens INTEGER NOT NULL DEFAULT 0,
 cost_usd REAL NOT NULL DEFAULT 0,
 baseline_usd REAL NOT NULL DEFAULT 0,
 duration_ms INTEGER NOT NULL DEFAULT 0,
 cache_hit INTEGER NOT NULL DEFAULT 0,
 stream INTEGER NOT NULL DEFAULT 0,
 attempts INTEGER NOT NULL DEFAULT 0,
 estimate_usd REAL NOT NULL DEFAULT 0,
 error TEXT NOT NULL DEFAULT '',
 content_stored INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_requests_ts ON requests(ts);
CREATE INDEX IF NOT EXISTS idx_requests_person ON requests(person_id, ts);
CREATE INDEX IF NOT EXISTS idx_requests_session ON requests(session_id, ts);
CREATE INDEX IF NOT EXISTS idx_requests_provider ON requests(provider, ts);

CREATE TABLE IF NOT EXISTS attempts (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 request_id TEXT NOT NULL,
 ts INTEGER NOT NULL,
 provider TEXT NOT NULL DEFAULT '',
 model TEXT NOT NULL DEFAULT '',
 server TEXT NOT NULL DEFAULT '',
 ok INTEGER NOT NULL DEFAULT 0,
 http_status INTEGER NOT NULL DEFAULT 0,
 error_class TEXT NOT NULL DEFAULT '',
 error TEXT NOT NULL DEFAULT '',
 input_tokens INTEGER NOT NULL DEFAULT 0,
 output_tokens INTEGER NOT NULL DEFAULT 0,
 cache_write_tokens INTEGER NOT NULL DEFAULT 0,
 cache_read_tokens INTEGER NOT NULL DEFAULT 0,
 cost_usd REAL NOT NULL DEFAULT 0,
 duration_ms INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_attempts_request ON attempts(request_id);

CREATE TABLE IF NOT EXISTS sessions (
 id TEXT PRIMARY KEY,
 hint TEXT NOT NULL DEFAULT '',
 person_id TEXT NOT NULL DEFAULT '',
 task TEXT NOT NULL DEFAULT '',
 tier TEXT NOT NULL DEFAULT '',
 effort TEXT NOT NULL DEFAULT '',
 provider TEXT NOT NULL DEFAULT '',
 model TEXT NOT NULL DEFAULT '',
 manual INTEGER NOT NULL DEFAULT 0,
 created_at INTEGER NOT NULL,
 last_used INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS people (
 id TEXT PRIMARY KEY,
 name TEXT NOT NULL,
 kind TEXT NOT NULL DEFAULT 'person',
 key_hash TEXT NOT NULL UNIQUE,
 key_prefix TEXT NOT NULL DEFAULT '',
 allowed_models TEXT NOT NULL DEFAULT '[]',
 daily_usd REAL NOT NULL DEFAULT 0,
 monthly_usd REAL NOT NULL DEFAULT 0,
 reset_interval TEXT NOT NULL DEFAULT '',
 expires_at INTEGER NOT NULL DEFAULT 0,
 rate_limit_per_min INTEGER NOT NULL DEFAULT 0,
 max_concurrency INTEGER NOT NULL DEFAULT 0,
 disabled INTEGER NOT NULL DEFAULT 0,
 created_at INTEGER NOT NULL,
 last_used INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS idx_people_kind ON people(kind);

CREATE TABLE IF NOT EXISTS invites (
 code_hash TEXT PRIMARY KEY,
 person_id TEXT NOT NULL DEFAULT '',
 name TEXT NOT NULL DEFAULT '',
 expires_at INTEGER NOT NULL,
 used_at INTEGER NOT NULL DEFAULT 0,
 created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS admin (
 id INTEGER PRIMARY KEY CHECK (id = 1),
 password_hash TEXT NOT NULL,
 created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS admin_sessions (
 token_hash TEXT PRIMARY KEY,
 csrf TEXT NOT NULL,
 expires_at INTEGER NOT NULL,
 created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS audit (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 ts INTEGER NOT NULL,
 actor TEXT NOT NULL DEFAULT '',
 action TEXT NOT NULL DEFAULT '',
 detail TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_audit_ts ON audit(ts);

CREATE TABLE IF NOT EXISTS reservations (
 id TEXT PRIMARY KEY,
 request_id TEXT NOT NULL,
 scope TEXT NOT NULL,
 amount REAL NOT NULL,
 created_at INTEGER NOT NULL,
 expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_reservations_scope ON reservations(scope);

CREATE TABLE IF NOT EXISTS provider_secrets (
 provider_id TEXT PRIMARY KEY,
 ciphertext TEXT NOT NULL,
 hint TEXT NOT NULL DEFAULT '',
 updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS provider_health (
 model_id TEXT PRIMARY KEY,
 consecutive_failures INTEGER NOT NULL DEFAULT 0,
 disabled_until INTEGER NOT NULL DEFAULT 0,
 last_error TEXT NOT NULL DEFAULT '',
 updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS quota (
 provider TEXT NOT NULL,
 kind TEXT NOT NULL,
 bucket TEXT NOT NULL,
 count INTEGER NOT NULL DEFAULT 0,
 updated_at INTEGER NOT NULL,
 PRIMARY KEY (provider, kind, bucket)
);

CREATE TABLE IF NOT EXISTS response_cache (
 key TEXT PRIMARY KEY,
 route TEXT NOT NULL,
 status INTEGER NOT NULL,
 headers TEXT NOT NULL,
 body BLOB NOT NULL,
 created_at INTEGER NOT NULL,
 expires_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_cache_expiry ON response_cache(expires_at);

CREATE TABLE IF NOT EXISTS pairings (
 id TEXT PRIMARY KEY,
 secret_hash TEXT NOT NULL UNIQUE,
 code_hash TEXT NOT NULL,
 device_name TEXT NOT NULL DEFAULT '',
 public_key TEXT NOT NULL DEFAULT '',
 status TEXT NOT NULL DEFAULT 'pending',
 person_id TEXT NOT NULL DEFAULT '',
 key_ciphertext TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL,
 expires_at INTEGER NOT NULL,
 delivered_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS rules_versions (
 id INTEGER PRIMARY KEY AUTOINCREMENT,
 body TEXT NOT NULL,
 note TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS free_candidates (
 id TEXT PRIMARY KEY,
 payload TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'new',
 source_url TEXT NOT NULL DEFAULT '',
 created_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS provider_limits (
 provider_id TEXT PRIMARY KEY,
 payload TEXT NOT NULL DEFAULT '{}',
 updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS content_logs (
 request_id TEXT PRIMARY KEY,
 session_id TEXT NOT NULL DEFAULT '',
 person_id TEXT NOT NULL DEFAULT '',
 ts INTEGER NOT NULL,
 request_body BLOB NOT NULL,
 response_body BLOB NOT NULL,
 expires_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS settings_meta (
 key TEXT PRIMARY KEY,
 value TEXT NOT NULL,
 updated_at INTEGER NOT NULL
);
`

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	dsn := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(schema); err != nil {
		db.Close()
		return nil, fmt.Errorf("migrate: %w", err)
	}
	// Forward-compatible migration for databases created before device keys.
	_, _ = db.Exec(`ALTER TABLE people ADD COLUMN public_key TEXT NOT NULL DEFAULT ''`)
	for _, q := range []string{
		`ALTER TABLE requests ADD COLUMN cost_input REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE requests ADD COLUMN cost_output REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE requests ADD COLUMN cost_cache_write REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE requests ADD COLUMN cost_cache_read REAL NOT NULL DEFAULT 0`,
		`ALTER TABLE people ADD COLUMN daily_requests INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE people ADD COLUMN monthly_requests INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE people ADD COLUMN daily_tokens INTEGER NOT NULL DEFAULT 0`,
		`ALTER TABLE people ADD COLUMN monthly_tokens INTEGER NOT NULL DEFAULT 0`,
	} {
		_, _ = db.Exec(q)
	}
	// 3.0: kişi artık "duraklatılmış" (disabled, geri alınabilir) ve "silinmiş"
	// (deleted) olarak ayrılır. Sütun yeni eklendiğinde (err == nil) bir kez:
	// 3.0 öncesinde disabled hep "iptal edilmiş" demekti; bunlar silinmiş sayılır.
	if _, err := db.Exec(`ALTER TABLE people ADD COLUMN deleted INTEGER NOT NULL DEFAULT 0`); err == nil {
		_, _ = db.Exec(`UPDATE people SET deleted=1 WHERE disabled=1`)
	}
	_ = os.Chmod(path, 0o600)
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func nowMS() int64 { return time.Now().UTC().UnixMilli() }

// --- requests ------------------------------------------------------------

func (s *Store) InsertRequest(r core.RequestRecord) error {
	_, err := s.db.Exec(`INSERT INTO requests
 (id,ts,session_id,person_id,person_name,app_id,source,inbound_format,task,tier,effort,provider,model,
  upstream_model,server,rule,reason,manual,status,http_status,input_tokens,output_tokens,cache_write_tokens,
  cache_read_tokens,cost_usd,cost_input,cost_output,cost_cache_write,cost_cache_read,baseline_usd,duration_ms,cache_hit,stream,attempts,estimate_usd,error,content_stored)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.TS.UnixMilli(), r.SessionID, r.PersonID, r.PersonName, r.AppID, r.Source,
		r.InboundFormat, r.Task, r.Tier, r.Effort, r.Provider, r.Model, r.UpstreamModel, r.Server,
		r.Rule, r.Reason, boolInt(r.Manual), r.Status, r.HTTPStatus,
		r.Usage.InputTokens, r.Usage.OutputTokens, r.Usage.CacheWriteTokens, r.Usage.CacheReadTokens,
		r.Cost.Total, r.Cost.Input, r.Cost.Output, r.Cost.CacheWrite, r.Cost.CacheRead, r.BaselineUSD, r.DurationMS, boolInt(r.CacheHit), boolInt(r.Stream),
		r.Attempts, r.EstimateUSD, r.Error, boolInt(r.ContentStored))
	return err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

type Attempt struct {
	RequestID  string
	TS         time.Time
	Provider   string
	Model      string
	Server     string
	OK         bool
	HTTPStatus int
	ErrorClass string
	Error      string
	Usage      core.Usage
	Cost       float64
	DurationMS int64
}

func (s *Store) InsertAttempt(a Attempt) error {
	_, err := s.db.Exec(`INSERT INTO attempts
 (request_id,ts,provider,model,server,ok,http_status,error_class,error,input_tokens,output_tokens,
  cache_write_tokens,cache_read_tokens,cost_usd,duration_ms)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		a.RequestID, a.TS.UnixMilli(), a.Provider, a.Model, a.Server, boolInt(a.OK), a.HTTPStatus,
		a.ErrorClass, a.Error, a.Usage.InputTokens, a.Usage.OutputTokens,
		a.Usage.CacheWriteTokens, a.Usage.CacheReadTokens, a.Cost, a.DurationMS)
	return err
}

type RequestFilter struct {
	Limit     int
	PersonID  string
	Provider  string
	Model     string
	Task      string
	SessionID string
	Since     time.Time
	OnlyGuest bool
	OnlyOwner bool
}

func (s *Store) ListRequests(f RequestFilter) ([]core.RequestRecord, error) {
	if f.Limit <= 0 {
		f.Limit = 100
	}
	if f.Limit > 1000 {
		f.Limit = 1000
	}
	var where []string
	var args []any
	if f.PersonID != "" {
		where = append(where, "person_id = ?")
		args = append(args, f.PersonID)
	}
	if f.Provider != "" {
		where = append(where, "provider = ?")
		args = append(args, f.Provider)
	}
	if f.Model != "" {
		where = append(where, "model = ?")
		args = append(args, f.Model)
	}
	if f.Task != "" {
		where = append(where, "task = ?")
		args = append(args, f.Task)
	}
	if f.SessionID != "" {
		where = append(where, "session_id = ?")
		args = append(args, f.SessionID)
	}
	if !f.Since.IsZero() {
		where = append(where, "ts >= ?")
		args = append(args, f.Since.UnixMilli())
	}
	if f.OnlyGuest {
		where = append(where, "person_id <> ''")
	}
	if f.OnlyOwner {
		where = append(where, "person_id = ''")
	}
	q := `SELECT id,ts,session_id,person_id,person_name,app_id,source,inbound_format,task,tier,effort,
 provider,model,upstream_model,server,rule,reason,manual,status,http_status,input_tokens,output_tokens,
 cache_write_tokens,cache_read_tokens,cost_usd,cost_input,cost_output,cost_cache_write,cost_cache_read,baseline_usd,duration_ms,cache_hit,stream,attempts,
 estimate_usd,error,content_stored FROM requests`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY ts DESC LIMIT ?"
	args = append(args, f.Limit)
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []core.RequestRecord
	for rows.Next() {
		r, err := scanRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func scanRequest(rows *sql.Rows) (core.RequestRecord, error) {
	var r core.RequestRecord
	var ts int64
	var manual, cacheHit, stream, contentStored int
	err := rows.Scan(&r.ID, &ts, &r.SessionID, &r.PersonID, &r.PersonName, &r.AppID, &r.Source,
		&r.InboundFormat, &r.Task, &r.Tier, &r.Effort, &r.Provider, &r.Model, &r.UpstreamModel,
		&r.Server, &r.Rule, &r.Reason, &manual, &r.Status, &r.HTTPStatus,
		&r.Usage.InputTokens, &r.Usage.OutputTokens, &r.Usage.CacheWriteTokens, &r.Usage.CacheReadTokens,
		&r.Cost.Total, &r.Cost.Input, &r.Cost.Output, &r.Cost.CacheWrite, &r.Cost.CacheRead, &r.BaselineUSD, &r.DurationMS, &cacheHit, &stream, &r.Attempts,
		&r.EstimateUSD, &r.Error, &contentStored)
	if err != nil {
		return r, err
	}
	r.TS = time.UnixMilli(ts)
	r.Manual = manual == 1
	r.CacheHit = cacheHit == 1
	r.Stream = stream == 1
	r.ContentStored = contentStored == 1
	r.Cost.Currency = "USD"
	return r, nil
}

func (s *Store) GetRequest(id string) (core.RequestRecord, []Attempt, error) {
	row := s.db.QueryRow(`SELECT id,ts,session_id,person_id,person_name,app_id,source,inbound_format,task,tier,effort,
 provider,model,upstream_model,server,rule,reason,manual,status,http_status,input_tokens,output_tokens,
 cache_write_tokens,cache_read_tokens,cost_usd,cost_input,cost_output,cost_cache_write,cost_cache_read,baseline_usd,duration_ms,cache_hit,stream,attempts,
 estimate_usd,error,content_stored FROM requests WHERE id = ?`, id)
	var r core.RequestRecord
	var ts int64
	var manual, cacheHit, stream, contentStored int
	err := row.Scan(&r.ID, &ts, &r.SessionID, &r.PersonID, &r.PersonName, &r.AppID, &r.Source,
		&r.InboundFormat, &r.Task, &r.Tier, &r.Effort, &r.Provider, &r.Model, &r.UpstreamModel,
		&r.Server, &r.Rule, &r.Reason, &manual, &r.Status, &r.HTTPStatus,
		&r.Usage.InputTokens, &r.Usage.OutputTokens, &r.Usage.CacheWriteTokens, &r.Usage.CacheReadTokens,
		&r.Cost.Total, &r.Cost.Input, &r.Cost.Output, &r.Cost.CacheWrite, &r.Cost.CacheRead, &r.BaselineUSD, &r.DurationMS, &cacheHit, &stream, &r.Attempts,
		&r.EstimateUSD, &r.Error, &contentStored)
	if err != nil {
		return r, nil, err
	}
	r.TS = time.UnixMilli(ts)
	r.Manual, r.CacheHit, r.Stream, r.ContentStored = manual == 1, cacheHit == 1, stream == 1, contentStored == 1
	r.Cost.Currency = "USD"
	rows, err := s.db.Query(`SELECT request_id,ts,provider,model,server,ok,http_status,error_class,error,
 input_tokens,output_tokens,cache_write_tokens,cache_read_tokens,cost_usd,duration_ms FROM attempts WHERE request_id = ? ORDER BY id`, id)
	if err != nil {
		return r, nil, err
	}
	defer rows.Close()
	var out []Attempt
	for rows.Next() {
		var a Attempt
		var ats int64
		var ok int
		if err := rows.Scan(&a.RequestID, &ats, &a.Provider, &a.Model, &a.Server, &ok, &a.HTTPStatus,
			&a.ErrorClass, &a.Error, &a.Usage.InputTokens, &a.Usage.OutputTokens,
			&a.Usage.CacheWriteTokens, &a.Usage.CacheReadTokens, &a.Cost, &a.DurationMS); err != nil {
			return r, nil, err
		}
		a.TS = time.UnixMilli(ats)
		a.OK = ok == 1
		out = append(out, a)
	}
	return r, out, rows.Err()
}

func (s *Store) SpendSince(since time.Time, personID string) (float64, error) {
	q := `SELECT COALESCE(SUM(cost_usd),0) FROM requests WHERE ts >= ?`
	args := []any{since.UnixMilli()}
	if personID != "" {
		q += " AND person_id = ?"
		args = append(args, personID)
	}
	var v float64
	err := s.db.QueryRow(q, args...).Scan(&v)
	return v, err
}

type StatRow struct {
	Key       string  `json:"key"`
	Requests  int64   `json:"requests"`
	CostUSD   float64 `json:"cost_usd"`
	Tokens    int64   `json:"tokens"`
	CacheRead int64   `json:"cache_read_tokens"`
	Errors    int64   `json:"errors"`
}

func (s *Store) Stats(group string, since time.Time) ([]StatRow, error) {
	col := map[string]string{
		"provider": "provider", "model": "model", "task": "task", "person": "person_name",
		"tier": "tier", "session": "session_id",
	}[group]
	if col == "" {
		return nil, errors.New("invalid group")
	}
	q := fmt.Sprintf(`SELECT %s, COUNT(*), COALESCE(SUM(cost_usd),0),
 COALESCE(SUM(input_tokens+output_tokens+cache_write_tokens+cache_read_tokens),0),
 COALESCE(SUM(cache_read_tokens),0),
 COALESCE(SUM(CASE WHEN status <> 'ok' THEN 1 ELSE 0 END),0)
 FROM requests WHERE ts >= ? GROUP BY %s ORDER BY 3 DESC`, col, col)
	rows, err := s.db.Query(q, since.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StatRow
	for rows.Next() {
		var r StatRow
		if err := rows.Scan(&r.Key, &r.Requests, &r.CostUSD, &r.Tokens, &r.CacheRead, &r.Errors); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type Totals struct {
	Requests    int64   `json:"requests"`
	OK          int64   `json:"ok"`
	Errors      int64   `json:"errors"`
	CostUSD     float64 `json:"cost_usd"`
	BaselineUSD float64 `json:"baseline_usd"`
	Tokens      int64   `json:"tokens"`
	CacheRead   int64   `json:"cache_read_tokens"`
	AvgMS       float64 `json:"avg_duration_ms"`
}

func (s *Store) Summary(since time.Time, personID string) (Totals, error) {
	var t Totals
	q := `SELECT COUNT(*),
 COALESCE(SUM(CASE WHEN status='ok' THEN 1 ELSE 0 END),0),
 COALESCE(SUM(CASE WHEN status<>'ok' THEN 1 ELSE 0 END),0),
 COALESCE(SUM(cost_usd),0), COALESCE(SUM(baseline_usd),0),
 COALESCE(SUM(input_tokens+output_tokens+cache_write_tokens+cache_read_tokens),0),
 COALESCE(SUM(cache_read_tokens),0), COALESCE(AVG(duration_ms),0)
 FROM requests WHERE ts >= ?`
	args := []any{since.UnixMilli()}
	if personID != "" {
		q += " AND person_id = ?"
		args = append(args, personID)
	}
	err := s.db.QueryRow(q, args...).Scan(&t.Requests, &t.OK, &t.Errors, &t.CostUSD,
		&t.BaselineUSD, &t.Tokens, &t.CacheRead, &t.AvgMS)
	return t, err
}

type Invite struct {
	PersonID  string    `json:"person_id"`
	Name      string    `json:"name"`
	ExpiresAt time.Time `json:"expires_at"`
	Used      bool      `json:"used"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Store) ListInvites() ([]Invite, error) {
	rows, err := s.db.Query(`SELECT person_id,name,expires_at,used_at,created_at FROM invites ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Invite
	for rows.Next() {
		var v Invite
		var exp, used, created int64
		if err := rows.Scan(&v.PersonID, &v.Name, &exp, &used, &created); err != nil {
			return nil, err
		}
		v.ExpiresAt = time.UnixMilli(exp)
		v.Used = used > 0
		v.CreatedAt = time.UnixMilli(created)
		out = append(out, v)
	}
	return out, rows.Err()
}

type DayPoint struct {
	Day      string  `json:"day"`
	CostUSD  float64 `json:"cost_usd"`
	Count    int64   `json:"count"`
	Tokens   int64   `json:"tokens"`
	Errors   int64   `json:"errors"`
	Requests int64   `json:"requests"`
}

// DailySeries, günlük kullanım grafiği için gün bazında istek, token ve hata
// döner. Boş günler de sıfırla doldurulur ki grafik kesintisiz görünsün.
func (s *Store) DailySeries(days int) ([]DayPoint, error) {
	if days <= 0 {
		days = 30
	}
	start := time.Now().UTC().AddDate(0, 0, -(days - 1)).Truncate(24 * time.Hour)
	rows, err := s.db.Query(`SELECT strftime('%Y-%m-%d', ts/1000, 'unixepoch') d,
 COALESCE(SUM(cost_usd),0), COUNT(*),
 COALESCE(SUM(input_tokens+output_tokens+cache_write_tokens+cache_read_tokens),0),
 COALESCE(SUM(CASE WHEN status <> 'ok' THEN 1 ELSE 0 END),0)
 FROM requests WHERE ts >= ? GROUP BY d ORDER BY d`, start.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byDay := map[string]DayPoint{}
	for rows.Next() {
		var p DayPoint
		if err := rows.Scan(&p.Day, &p.CostUSD, &p.Count, &p.Tokens, &p.Errors); err != nil {
			return nil, err
		}
		p.Requests = p.Count
		byDay[p.Day] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]DayPoint, 0, days)
	for i := 0; i < days; i++ {
		day := start.AddDate(0, 0, i).Format("2006-01-02")
		p, ok := byDay[day]
		if !ok {
			p = DayPoint{Day: day}
		}
		out = append(out, p)
	}
	return out, nil
}

// monthSeriesStart, N aylık serinin ilk ayının 1'i. Önce ayın 1'ine çekilir, sonra
// aylar geri gidilir: 29-31'inde doğrudan AddDate taşar (31 Mart - 1 ay = 3 Mart).
func monthSeriesStart(now time.Time, months int) time.Time {
	return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -(months - 1), 0)
}

// MonthlySeries, son N ayın kullanım toplamlarını döner.
func (s *Store) MonthlySeries(months int) ([]DayPoint, error) {
	if months <= 0 {
		months = 12
	}
	first := monthSeriesStart(time.Now().UTC(), months)
	rows, err := s.db.Query(`SELECT strftime('%Y-%m', ts/1000, 'unixepoch') m,
 COALESCE(SUM(cost_usd),0), COUNT(*),
 COALESCE(SUM(input_tokens+output_tokens+cache_write_tokens+cache_read_tokens),0),
 COALESCE(SUM(CASE WHEN status <> 'ok' THEN 1 ELSE 0 END),0)
 FROM requests WHERE ts >= ? GROUP BY m ORDER BY m`, first.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	byMonth := map[string]DayPoint{}
	for rows.Next() {
		var p DayPoint
		if err := rows.Scan(&p.Day, &p.CostUSD, &p.Count, &p.Tokens, &p.Errors); err != nil {
			return nil, err
		}
		p.Requests = p.Count
		byMonth[p.Day] = p
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := make([]DayPoint, 0, months)
	for i := 0; i < months; i++ {
		key := first.AddDate(0, i, 0).Format("2006-01")
		p, ok := byMonth[key]
		if !ok {
			p = DayPoint{Day: key}
		}
		out = append(out, p)
	}
	return out, nil
}

func (s *Store) DailySpend(days int) ([]DayPoint, error) {
	if days <= 0 {
		days = 30
	}
	// DailySeries ile aynı pencere: bugün dahil son N gün.
	start := time.Now().UTC().AddDate(0, 0, -(days - 1)).Truncate(24 * time.Hour)
	rows, err := s.db.Query(`SELECT strftime('%Y-%m-%d', ts/1000, 'unixepoch') d, SUM(cost_usd), COUNT(*)
 FROM requests WHERE ts >= ? GROUP BY d ORDER BY d`, start.UnixMilli())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DayPoint
	for rows.Next() {
		var p DayPoint
		if err := rows.Scan(&p.Day, &p.CostUSD, &p.Count); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CacheRatio(since time.Time) (float64, int64, error) {
	var total, hits int64
	err := s.db.QueryRow(`SELECT COUNT(*), COALESCE(SUM(CASE WHEN cache_read_tokens > 0 THEN 1 ELSE 0 END),0)
 FROM requests WHERE ts >= ? AND status = 'ok'`, since.UnixMilli()).Scan(&total, &hits)
	if err != nil {
		return 0, 0, err
	}
	if total == 0 {
		return 0, 0, nil
	}
	return float64(hits) / float64(total), total, nil
}

// --- sessions ------------------------------------------------------------

type Session struct {
	ID        string
	Hint      string
	PersonID  string
	Task      string
	Tier      string
	Effort    string
	Provider  string
	Model     string
	Manual    bool
	CreatedAt time.Time
	LastUsed  time.Time
}

func sessionKey(personID, hint string) string {
	return personID + "\x1f" + hint
}

func (s *Store) GetSession(personID, hint string) (Session, bool, error) {
	var x Session
	var created, used int64
	var manual int
	err := s.db.QueryRow(`SELECT id,hint,person_id,task,tier,effort,provider,model,manual,created_at,last_used
 FROM sessions WHERE id = ?`, sessionKey(personID, hint)).
		Scan(&x.ID, &x.Hint, &x.PersonID, &x.Task, &x.Tier, &x.Effort, &x.Provider, &x.Model, &manual, &created, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return x, false, nil
	}
	if err != nil {
		return x, false, err
	}
	x.Manual = manual == 1
	x.CreatedAt = time.UnixMilli(created)
	x.LastUsed = time.UnixMilli(used)
	return x, true, nil
}

func (s *Store) PutSession(x Session) error {
	now := nowMS()
	if x.CreatedAt.IsZero() {
		x.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.Exec(`INSERT INTO sessions (id,hint,person_id,task,tier,effort,provider,model,manual,created_at,last_used)
 VALUES (?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET task=excluded.task,tier=excluded.tier,effort=excluded.effort,
 provider=excluded.provider,model=excluded.model,manual=excluded.manual,last_used=excluded.last_used`,
		sessionKey(x.PersonID, x.Hint), x.Hint, x.PersonID, x.Task, x.Tier, x.Effort,
		x.Provider, x.Model, boolInt(x.Manual), x.CreatedAt.UnixMilli(), now)
	return err
}

func (s *Store) TouchSession(personID, hint string) {
	_, _ = s.db.Exec(`UPDATE sessions SET last_used = ? WHERE id = ?`, nowMS(), sessionKey(personID, hint))
}

func (s *Store) DeleteSession(personID, hint string) {
	_, _ = s.db.Exec(`DELETE FROM sessions WHERE id = ?`, sessionKey(personID, hint))
}

func (s *Store) DeleteAllSessions() {
	_, _ = s.db.Exec(`DELETE FROM sessions`)
}

func (s *Store) PurgeIdleSessions(idle time.Duration) int64 {
	res, err := s.db.Exec(`DELETE FROM sessions WHERE last_used < ?`, time.Now().Add(-idle).UnixMilli())
	if err != nil {
		return 0
	}
	n, _ := res.RowsAffected()
	return n
}

// --- people --------------------------------------------------------------

type Person struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Kind      string `json:"kind"` // person|app
	KeyPrefix string `json:"key_prefix"`
	// KeyHash yalnız yedek/geri yükleme için okunur; API'ye asla yazılmaz.
	KeyHash         string    `json:"-"`
	PublicKey       string    `json:"public_key,omitempty"`
	AllowedModels   []string  `json:"allowed_models"`
	DailyUSD        float64   `json:"daily_usd,omitempty"`
	MonthlyUSD      float64   `json:"monthly_usd,omitempty"`
	DailyRequests   int64     `json:"daily_requests"`
	MonthlyRequests int64     `json:"monthly_requests"`
	DailyTokens     int64     `json:"daily_tokens"`
	MonthlyTokens   int64     `json:"monthly_tokens"`
	ResetInterval   string    `json:"reset_interval"`
	ExpiresAt       time.Time `json:"expires_at,omitempty"`
	RateLimitPerMin int       `json:"rate_limit_per_min"`
	MaxConcurrency  int       `json:"max_concurrency"`
	// Disabled: duraklatılmış (geri alınabilir). Deleted: silinmiş; her zaman
	// Disabled de olur, listelerde görünmez, yalnız geçmiş kayıtlar için tutulur.
	Disabled  bool      `json:"disabled"`
	Deleted   bool      `json:"deleted"`
	CreatedAt time.Time `json:"created_at"`
	LastUsed  time.Time `json:"last_used"`
}

func (s *Store) CreatePerson(p Person, keyHash string) error {
	am, _ := json.Marshal(p.AllowedModels)
	if p.ID == "" {
		return errors.New("person id required")
	}
	if p.Kind == "" {
		p.Kind = "person"
	}
	var exp int64
	if !p.ExpiresAt.IsZero() {
		exp = p.ExpiresAt.UnixMilli()
	}
	_, err := s.db.Exec(`INSERT INTO people (id,name,kind,key_hash,key_prefix,public_key,allowed_models,daily_usd,monthly_usd,
 daily_requests,monthly_requests,daily_tokens,monthly_tokens,
 reset_interval,expires_at,rate_limit_per_min,max_concurrency,disabled,created_at,last_used)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,0)`,
		p.ID, p.Name, p.Kind, keyHash, p.KeyPrefix, p.PublicKey, string(am), p.DailyUSD, p.MonthlyUSD,
		p.DailyRequests, p.MonthlyRequests, p.DailyTokens, p.MonthlyTokens,
		p.ResetInterval, exp, p.RateLimitPerMin, p.MaxConcurrency, boolInt(p.Disabled), nowMS())
	return err
}

func (s *Store) PersonByKeyHash(hash string) (Person, bool, error) {
	return s.scanPerson(s.db.QueryRow(personSelect+` WHERE key_hash = ?`, hash))
}

func (s *Store) PersonByID(id string) (Person, bool, error) {
	return s.scanPerson(s.db.QueryRow(personSelect+` WHERE id = ?`, id))
}

const personSelect = `SELECT id,name,kind,key_hash,key_prefix,public_key,allowed_models,daily_usd,monthly_usd,daily_requests,monthly_requests,daily_tokens,monthly_tokens,reset_interval,
 expires_at,rate_limit_per_min,max_concurrency,disabled,deleted,created_at,last_used FROM people`

// rowScanner, *sql.Row ve *sql.Rows için ortak Scan arayüzüdür.
type rowScanner interface{ Scan(dest ...any) error }

func scanPersonRow(row rowScanner) (Person, error) {
	var p Person
	var am string
	var exp, created, used int64
	var disabled, deleted int
	err := row.Scan(&p.ID, &p.Name, &p.Kind, &p.KeyHash, &p.KeyPrefix, &p.PublicKey, &am, &p.DailyUSD, &p.MonthlyUSD, &p.DailyRequests, &p.MonthlyRequests, &p.DailyTokens, &p.MonthlyTokens,
		&p.ResetInterval, &exp, &p.RateLimitPerMin, &p.MaxConcurrency, &disabled, &deleted, &created, &used)
	if err != nil {
		return p, err
	}
	_ = json.Unmarshal([]byte(am), &p.AllowedModels)
	p.Disabled = disabled == 1
	p.Deleted = deleted == 1
	if exp > 0 {
		p.ExpiresAt = time.UnixMilli(exp)
	}
	p.CreatedAt = time.UnixMilli(created)
	if used > 0 {
		p.LastUsed = time.UnixMilli(used)
	}
	return p, nil
}

func (s *Store) scanPerson(row *sql.Row) (Person, bool, error) {
	p, err := scanPersonRow(row)
	if errors.Is(err, sql.ErrNoRows) {
		return p, false, nil
	}
	if err != nil {
		return p, false, err
	}
	return p, true, nil
}

// ListPeople silinmiş (deleted) kişileri DÖNDÜRMEZ; PersonByID/PersonByKeyHash döndürür.
func (s *Store) ListPeople() ([]Person, error) {
	rows, err := s.db.Query(personSelect + ` WHERE deleted = 0 ORDER BY created_at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Person
	for rows.Next() {
		p, err := scanPersonRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CountPeople(includeDisabled bool) (int, error) {
	// Silinmiş kişiler hiçbir durumda sayılmaz.
	q := `SELECT COUNT(*) FROM people WHERE deleted = 0`
	if !includeDisabled {
		q += ` AND disabled = 0 AND (expires_at = 0 OR expires_at > ` + fmt.Sprint(nowMS()) + `)`
	}
	var n int
	err := s.db.QueryRow(q).Scan(&n)
	return n, err
}

func (s *Store) UpdatePerson(p Person) error {
	am, _ := json.Marshal(p.AllowedModels)
	var exp int64
	if !p.ExpiresAt.IsZero() {
		exp = p.ExpiresAt.UnixMilli()
	}
	_, err := s.db.Exec(`UPDATE people SET name=?,kind=?,public_key=?,allowed_models=?,daily_usd=?,monthly_usd=?,daily_requests=?,monthly_requests=?,daily_tokens=?,monthly_tokens=?,
 reset_interval=?,expires_at=?,rate_limit_per_min=?,max_concurrency=?,disabled=? WHERE id=?`,
		p.Name, p.Kind, p.PublicKey, string(am), p.DailyUSD, p.MonthlyUSD, p.DailyRequests, p.MonthlyRequests, p.DailyTokens, p.MonthlyTokens, p.ResetInterval, exp,
		p.RateLimitPerMin, p.MaxConcurrency, boolInt(p.Disabled), p.ID)
	return err
}

// UpdatePersonProfile, kişinin ad/tür/kota/süre alanlarını yazar; disabled,
// anahtar ve genel anahtar alanlarına dokunmaz (eşzamanlı iptal ezilmesin).
func (s *Store) UpdatePersonProfile(p Person) error {
	am, _ := json.Marshal(p.AllowedModels)
	var exp int64
	if !p.ExpiresAt.IsZero() {
		exp = p.ExpiresAt.UnixMilli()
	}
	res, err := s.db.Exec(`UPDATE people SET name=?,kind=?,allowed_models=?,daily_requests=?,monthly_requests=?,daily_tokens=?,monthly_tokens=?,
 reset_interval=?,expires_at=?,rate_limit_per_min=?,max_concurrency=? WHERE id=?`,
		p.Name, p.Kind, string(am), p.DailyRequests, p.MonthlyRequests, p.DailyTokens, p.MonthlyTokens, p.ResetInterval, exp,
		p.RateLimitPerMin, p.MaxConcurrency, p.ID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("person not found")
	}
	return nil
}

// PersonLimits, bir kişinin yalnız kullanım sınırı alanlarıdır.
type PersonLimits struct {
	ID              string
	DailyRequests   int64
	MonthlyRequests int64
	DailyTokens     int64
	MonthlyTokens   int64
}

// UpdatePeopleLimits, birden çok kişinin yalnız sınır sütunlarını tek işlemde
// yazar (oku-değiştir-yaz yok: eşzamanlı başka alan değişiklikleri ezilmez).
// Bir kişi yoksa hiçbiri yazılmaz.
func (s *Store) UpdatePeopleLimits(ls []PersonLimits) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, l := range ls {
		res, err := tx.Exec(`UPDATE people SET daily_requests=?,monthly_requests=?,daily_tokens=?,monthly_tokens=? WHERE id=?`,
			l.DailyRequests, l.MonthlyRequests, l.DailyTokens, l.MonthlyTokens, l.ID)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return fmt.Errorf("person %s not found", l.ID)
		}
	}
	return tx.Commit()
}

func (s *Store) DisablePerson(id string, disabled bool) error {
	_, err := s.db.Exec(`UPDATE people SET disabled=? WHERE id=?`, boolInt(disabled), id)
	return err
}

// MarkPersonDeleted kişiyi "silinmiş" yapar (deleted=1, disabled=1). Satır geçmiş
// istek kayıtlarındaki ad çözümü için tutulur; anahtar özeti kalır ama kimlik
// doğrulama disabled yüzünden reddeder.
func (s *Store) MarkPersonDeleted(id string) error {
	_, err := s.db.Exec(`UPDATE people SET deleted=1, disabled=1 WHERE id=?`, id)
	return err
}

// RestorePerson disabled ve deleted bayraklarını temizler (yalnız master'ın
// yeniden canlandırılması için; kullanıcı arayüzünden silinmiş kişi geri gelmez).
func (s *Store) RestorePerson(id string) error {
	_, err := s.db.Exec(`UPDATE people SET deleted=0, disabled=0 WHERE id=?`, id)
	return err
}

// PurgeDeletedPerson, aynı kimlik ya da anahtar özetini taşıyan SİLİNMİŞ satırı
// kalıcı siler (yedekten geri yüklemede çakışma olmasın diye).
func (s *Store) PurgeDeletedPerson(id, keyHash string) error {
	_, err := s.db.Exec(`DELETE FROM people WHERE deleted=1 AND (id=? OR key_hash=?)`, id, keyHash)
	return err
}

// ResetPersonKey yalnız anahtar özetini/önekini değiştirir; iptal edilmiş
// (disabled) kişiyi yeniden AÇMAZ. Kişi yoksa hata döner.
func (s *Store) ResetPersonKey(id, hash, prefix string) error {
	res, err := s.db.Exec(`UPDATE people SET key_hash=?, key_prefix=? WHERE id=?`, hash, prefix, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("person not found")
	}
	return nil
}

func (s *Store) DeletePerson(id string) error {
	_, err := s.db.Exec(`DELETE FROM people WHERE id=?`, id)
	return err
}

func (s *Store) SetPersonPublicKey(id, pub string) error {
	_, err := s.db.Exec(`UPDATE people SET public_key=? WHERE id=?`, pub, id)
	return err
}

func (s *Store) TouchPerson(id string) {
	_, _ = s.db.Exec(`UPDATE people SET last_used=? WHERE id=?`, nowMS(), id)
}

// --- invites / pairing ---------------------------------------------------

func (s *Store) CreateInvite(codeHash, personID, name string, expires time.Time) error {
	_, err := s.db.Exec(`INSERT INTO invites (code_hash,person_id,name,expires_at,created_at) VALUES (?,?,?,?,?)`,
		codeHash, personID, name, expires.UnixMilli(), nowMS())
	return err
}

func (s *Store) RedeemInvite(codeHash string) (string, string, bool, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return "", "", false, err
	}
	defer tx.Rollback()
	var personID, name string
	var exp, used int64
	err = tx.QueryRow(`SELECT person_id,name,expires_at,used_at FROM invites WHERE code_hash=?`, codeHash).
		Scan(&personID, &name, &exp, &used)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	if err != nil {
		return "", "", false, err
	}
	if used != 0 || exp < nowMS() {
		return "", "", false, nil
	}
	if _, err := tx.Exec(`UPDATE invites SET used_at=? WHERE code_hash=?`, nowMS(), codeHash); err != nil {
		return "", "", false, err
	}
	return personID, name, true, tx.Commit()
}

func (s *Store) CreatePairing(id, secretHash, codeHash, device, pubkey, personID string, expires time.Time) error {
	_, err := s.db.Exec(`INSERT INTO pairings (id,secret_hash,code_hash,device_name,public_key,status,person_id,created_at,expires_at)
 VALUES (?,?,?,?,?,'pending',?,?,?)`, id, secretHash, codeHash, device, pubkey, personID, nowMS(), expires.UnixMilli())
	return err
}

type Pairing struct {
	ID         string
	DeviceName string
	PublicKey  string
	Status     string
	PersonID   string
	CreatedAt  time.Time
	ExpiresAt  time.Time
	Delivered  bool
}

func (s *Store) ListPairings() ([]Pairing, error) {
	rows, err := s.db.Query(`SELECT id,device_name,public_key,status,person_id,created_at,expires_at,delivered_at
 FROM pairings ORDER BY created_at DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Pairing
	for rows.Next() {
		var p Pairing
		var created, exp, delivered int64
		if err := rows.Scan(&p.ID, &p.DeviceName, &p.PublicKey, &p.Status, &p.PersonID, &created, &exp, &delivered); err != nil {
			return nil, err
		}
		p.CreatedAt = time.UnixMilli(created)
		p.ExpiresAt = time.UnixMilli(exp)
		p.Delivered = delivered > 0
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) PairingByID(id string) (Pairing, string, bool, error) {
	var p Pairing
	var created, exp, delivered int64
	var keyCipher string
	err := s.db.QueryRow(`SELECT id,device_name,public_key,status,person_id,created_at,expires_at,delivered_at,key_ciphertext
 FROM pairings WHERE id=?`, id).Scan(&p.ID, &p.DeviceName, &p.PublicKey, &p.Status, &p.PersonID,
		&created, &exp, &delivered, &keyCipher)
	if errors.Is(err, sql.ErrNoRows) {
		return p, "", false, nil
	}
	if err != nil {
		return p, "", false, err
	}
	p.CreatedAt = time.UnixMilli(created)
	p.ExpiresAt = time.UnixMilli(exp)
	p.Delivered = delivered > 0
	return p, keyCipher, true, nil
}

// ErrPairingNotPending: eşleştirme artık bekleyen durumda değil (çift onay/ret).
var ErrPairingNotPending = errors.New("pairing is not pending")

func (s *Store) ApprovePairing(id, personID, keyCipher string) error {
	res, err := s.db.Exec(`UPDATE pairings SET status='approved',person_id=?,key_ciphertext=? WHERE id=? AND status='pending'`,
		personID, keyCipher, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPairingNotPending
	}
	return nil
}

// ApprovePairingWithKey, eşleştirmeyi onaylar ve kişinin anahtar özetini (varsa
// genel anahtarını) tek işlemde yazar: çift onay ikinci kez anahtarı
// değiştirmez, yarım kalan durum oluşmaz.
func (s *Store) ApprovePairingWithKey(id, personID, keyCipher, keyHash, keyPrefix, publicKey string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`UPDATE pairings SET status='approved',person_id=?,key_ciphertext=? WHERE id=? AND status='pending'`,
		personID, keyCipher, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrPairingNotPending
	}
	res, err = tx.Exec(`UPDATE people SET key_hash=?, key_prefix=? WHERE id=?`, keyHash, keyPrefix, personID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return errors.New("person not found")
	}
	if publicKey != "" {
		if _, err := tx.Exec(`UPDATE people SET public_key=? WHERE id=?`, publicKey, personID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DenyPairing(id string) error {
	_, err := s.db.Exec(`UPDATE pairings SET status='denied' WHERE id=? AND status='pending'`, id)
	return err
}

func (s *Store) PairingBySecret(hash string) (Pairing, string, bool, error) {
	var p Pairing
	var created, exp, delivered int64
	var keyCipher string
	err := s.db.QueryRow(`SELECT id,device_name,public_key,status,person_id,created_at,expires_at,delivered_at,key_ciphertext
 FROM pairings WHERE secret_hash=?`, hash).Scan(&p.ID, &p.DeviceName, &p.PublicKey, &p.Status, &p.PersonID,
		&created, &exp, &delivered, &keyCipher)
	if errors.Is(err, sql.ErrNoRows) {
		return p, "", false, nil
	}
	if err != nil {
		return p, "", false, err
	}
	p.CreatedAt = time.UnixMilli(created)
	p.ExpiresAt = time.UnixMilli(exp)
	p.Delivered = delivered > 0
	return p, keyCipher, true, nil
}

func (s *Store) MarkPairingDelivered(id string) {
	_, _ = s.db.Exec(`UPDATE pairings SET delivered_at=?, key_ciphertext='' WHERE id=?`, nowMS(), id)
}

func (s *Store) DeviceByPublicKey(pub string) (Person, bool, error) {
	return s.PersonByKeyHash("device:" + pub)
}

// --- admin ---------------------------------------------------------------

func (s *Store) AdminHash() (string, bool, error) {
	var h string
	err := s.db.QueryRow(`SELECT password_hash FROM admin WHERE id=1`).Scan(&h)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return h, err == nil, err
}

// SetAdminHashIfEmpty, parolayı yalnız hiç belirlenmemişse yazar (ilk kurulum).
// İki kurulum aynı anda gelirse yalnız biri true alır; oturumlara dokunmaz.
func (s *Store) SetAdminHashIfEmpty(hash string) (bool, error) {
	res, err := s.db.Exec(`INSERT INTO admin (id,password_hash,created_at) VALUES (1,?,?)
 ON CONFLICT(id) DO NOTHING`, hash, nowMS())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}

func (s *Store) SetAdminHash(hash string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO admin (id,password_hash,created_at) VALUES (1,?,?)
 ON CONFLICT(id) DO UPDATE SET password_hash=excluded.password_hash`, hash, nowMS()); err != nil {
		return err
	}
	// Parola değişince/sıfırlanınca sızmış oturumlar düşsün.
	if _, err := tx.Exec(`DELETE FROM admin_sessions`); err != nil {
		return err
	}
	return tx.Commit()
}

// SetAdminHashKeepSession parolayı değiştirir ve keepTokenHash dışındaki TÜM
// yönetim oturumlarını siler (değiştiren oturum açık kalır).
func (s *Store) SetAdminHashKeepSession(hash, keepTokenHash string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO admin (id,password_hash,created_at) VALUES (1,?,?)
 ON CONFLICT(id) DO UPDATE SET password_hash=excluded.password_hash`, hash, nowMS()); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM admin_sessions WHERE token_hash <> ?`, keepTokenHash); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Store) CreateAdminSession(tokenHash, csrf string, expires time.Time) error {
	_, err := s.db.Exec(`INSERT INTO admin_sessions (token_hash,csrf,expires_at,created_at) VALUES (?,?,?,?)`,
		tokenHash, csrf, expires.UnixMilli(), nowMS())
	return err
}

func (s *Store) AdminSession(tokenHash string) (csrf string, ok bool, err error) {
	err = s.db.QueryRow(`SELECT csrf FROM admin_sessions WHERE token_hash=? AND expires_at>?`, tokenHash, nowMS()).Scan(&csrf)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return csrf, err == nil, err
}

func (s *Store) DeleteAdminSession(tokenHash string) {
	_, _ = s.db.Exec(`DELETE FROM admin_sessions WHERE token_hash=?`, tokenHash)
}

func (s *Store) PurgeAdminSessions() {
	_, _ = s.db.Exec(`DELETE FROM admin_sessions WHERE expires_at<=?`, nowMS())
}

func (s *Store) Audit(actor, action, detail string) {
	_, _ = s.db.Exec(`INSERT INTO audit (ts,actor,action,detail) VALUES (?,?,?,?)`, nowMS(), actor, action, detail)
}

type AuditRow struct {
	TS     time.Time `json:"ts"`
	Actor  string    `json:"actor"`
	Action string    `json:"action"`
	Detail string    `json:"detail"`
}

func (s *Store) ListAudit(limit int) ([]AuditRow, error) {
	if limit <= 0 {
		limit = 200
	}
	rows, err := s.db.Query(`SELECT ts,actor,action,detail FROM audit ORDER BY id DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AuditRow
	for rows.Next() {
		var a AuditRow
		var ts int64
		if err := rows.Scan(&ts, &a.Actor, &a.Action, &a.Detail); err != nil {
			return nil, err
		}
		a.TS = time.UnixMilli(ts)
		out = append(out, a)
	}
	return out, rows.Err()
}

// --- reservations / budget ----------------------------------------------

func (s *Store) InsertReservation(id, requestID, scope string, amount float64, ttl time.Duration) error {
	_, err := s.db.Exec(`INSERT INTO reservations (id,request_id,scope,amount,created_at,expires_at) VALUES (?,?,?,?,?,?)`,
		id, requestID, scope, amount, nowMS(), time.Now().Add(ttl).UnixMilli())
	return err
}

func (s *Store) ReleaseReservation(requestID string) {
	_, _ = s.db.Exec(`DELETE FROM reservations WHERE request_id=?`, requestID)
}

func (s *Store) ReservedForScope(scope string) (float64, error) {
	var v float64
	err := s.db.QueryRow(`SELECT COALESCE(SUM(amount),0) FROM reservations WHERE scope=? AND expires_at>?`,
		scope, nowMS()).Scan(&v)
	return v, err
}

func (s *Store) PurgeReservations() {
	_, _ = s.db.Exec(`DELETE FROM reservations WHERE expires_at<=?`, nowMS())
}

// --- provider secrets / health ------------------------------------------

func (s *Store) SetProviderSecret(providerID, ciphertext, hint string) error {
	_, err := s.db.Exec(`INSERT INTO provider_secrets (provider_id,ciphertext,hint,updated_at) VALUES (?,?,?,?)
 ON CONFLICT(provider_id) DO UPDATE SET ciphertext=excluded.ciphertext,hint=excluded.hint,updated_at=excluded.updated_at`,
		providerID, ciphertext, hint, nowMS())
	return err
}

func (s *Store) ProviderSecret(providerID string) (ciphertext, hint string, ok bool, err error) {
	err = s.db.QueryRow(`SELECT ciphertext,hint FROM provider_secrets WHERE provider_id=?`, providerID).Scan(&ciphertext, &hint)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", false, nil
	}
	return ciphertext, hint, err == nil, err
}

func (s *Store) DeleteProviderSecret(providerID string) {
	_, _ = s.db.Exec(`DELETE FROM provider_secrets WHERE provider_id=?`, providerID)
}

type HealthRow struct {
	ModelID       string    `json:"model_id"`
	Failures      int       `json:"consecutive_failures"`
	DisabledUntil time.Time `json:"disabled_until,omitempty"`
	LastError     string    `json:"last_error"`
	UpdatedAt     time.Time `json:"updated_at"`
}

func (s *Store) SetHealth(modelID string, failures int, until time.Time, lastErr string) {
	_, _ = s.db.Exec(`INSERT INTO provider_health (model_id,consecutive_failures,disabled_until,last_error,updated_at)
 VALUES (?,?,?,?,?) ON CONFLICT(model_id) DO UPDATE SET consecutive_failures=excluded.consecutive_failures,
 disabled_until=excluded.disabled_until,last_error=excluded.last_error,updated_at=excluded.updated_at`,
		modelID, failures, until.UnixMilli(), lastErr, nowMS())
}

func (s *Store) Health(modelID string) (failures int, until time.Time, lastErr string, err error) {
	var u int64
	err = s.db.QueryRow(`SELECT consecutive_failures,disabled_until,last_error FROM provider_health WHERE model_id=?`, modelID).
		Scan(&failures, &u, &lastErr)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, time.Time{}, "", nil
	}
	if u > 0 {
		until = time.UnixMilli(u)
	}
	return failures, until, lastErr, err
}

// ClearHealth, bir modelin sağlık kaydını siler; modelID boşsa hepsini siler.
func (s *Store) ClearHealth(modelID string) error {
	_, err := s.db.Exec(`DELETE FROM provider_health WHERE ? = '' OR model_id = ?`, modelID, modelID)
	return err
}

func (s *Store) ListHealth() ([]HealthRow, error) {
	rows, err := s.db.Query(`SELECT model_id,consecutive_failures,disabled_until,last_error,updated_at FROM provider_health ORDER BY model_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []HealthRow
	for rows.Next() {
		var h HealthRow
		var until, updated int64
		if err := rows.Scan(&h.ModelID, &h.Failures, &until, &h.LastError, &updated); err != nil {
			return nil, err
		}
		h.UpdatedAt = time.UnixMilli(updated)
		if until > 0 {
			h.DisabledUntil = time.UnixMilli(until)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

// --- provider limits -----------------------------------------------------

func (s *Store) SetProviderLimit(providerID string, payload []byte) error {
	_, err := s.db.Exec(`INSERT INTO provider_limits (provider_id,payload,updated_at) VALUES (?,?,?)
 ON CONFLICT(provider_id) DO UPDATE SET payload=excluded.payload,updated_at=excluded.updated_at`,
		providerID, string(payload), nowMS())
	return err
}

type ProviderLimit struct {
	ProviderID string          `json:"provider_id"`
	Payload    json.RawMessage `json:"payload"`
	UpdatedAt  time.Time       `json:"updated_at"`
}

func (s *Store) ListProviderLimits() ([]ProviderLimit, error) {
	rows, err := s.db.Query(`SELECT provider_id,payload,updated_at FROM provider_limits ORDER BY provider_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProviderLimit
	for rows.Next() {
		var p ProviderLimit
		var payload string
		var ts int64
		if err := rows.Scan(&p.ProviderID, &payload, &ts); err != nil {
			return nil, err
		}
		p.Payload = json.RawMessage(payload)
		p.UpdatedAt = time.UnixMilli(ts)
		out = append(out, p)
	}
	return out, rows.Err()
}

// --- quota ---------------------------------------------------------------

func (s *Store) IncrQuota(provider, kind, bucket string) (int64, error) {
	return s.IncrQuotaN(provider, kind, bucket, 1)
}

func (s *Store) IncrQuotaN(provider, kind, bucket string, delta int64) (int64, error) {
	if delta == 0 {
		return s.Quota(provider, kind, bucket)
	}
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`INSERT INTO quota (provider,kind,bucket,count,updated_at) VALUES (?,?,?,?,?)
 ON CONFLICT(provider,kind,bucket) DO UPDATE SET count=MAX(0,count+?),updated_at=excluded.updated_at`,
		provider, kind, bucket, maxInt64(0, delta), nowMS(), delta); err != nil {
		return 0, err
	}
	var n int64
	if err := tx.QueryRow(`SELECT count FROM quota WHERE provider=? AND kind=? AND bucket=?`, provider, kind, bucket).Scan(&n); err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func (s *Store) ResetQuota(provider, kind, bucket string) (int64, error) {
	_, err := s.db.Exec(`DELETE FROM quota WHERE provider=? AND kind=? AND bucket=?`, provider, kind, bucket)
	return 0, err
}

func (s *Store) Quota(provider, kind, bucket string) (int64, error) {
	var n int64
	err := s.db.QueryRow(`SELECT count FROM quota WHERE provider=? AND kind=? AND bucket=?`, provider, kind, bucket).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return n, err
}

// --- response cache ------------------------------------------------------

type CachedResponse struct {
	Route   string
	Status  int
	Headers string
	Body    []byte
}

func (s *Store) CacheGet(key string) (CachedResponse, bool, error) {
	var c CachedResponse
	var exp int64
	err := s.db.QueryRow(`SELECT route,status,headers,body,expires_at FROM response_cache WHERE key=?`, key).
		Scan(&c.Route, &c.Status, &c.Headers, &c.Body, &exp)
	if errors.Is(err, sql.ErrNoRows) {
		return c, false, nil
	}
	if err != nil {
		return c, false, err
	}
	if exp < nowMS() {
		_, _ = s.db.Exec(`DELETE FROM response_cache WHERE key=?`, key)
		return c, false, nil
	}
	return c, true, nil
}

func (s *Store) CachePut(key, route string, status int, headers string, body []byte, ttl time.Duration) error {
	_, err := s.db.Exec(`INSERT INTO response_cache (key,route,status,headers,body,created_at,expires_at)
 VALUES (?,?,?,?,?,?,?) ON CONFLICT(key) DO UPDATE SET route=excluded.route,status=excluded.status,
 headers=excluded.headers,body=excluded.body,created_at=excluded.created_at,expires_at=excluded.expires_at`,
		key, route, status, headers, body, nowMS(), time.Now().Add(ttl).UnixMilli())
	return err
}

func (s *Store) PurgeCaches() {
	_, _ = s.db.Exec(`DELETE FROM response_cache WHERE expires_at<=?`, nowMS())
}

// --- retention -----------------------------------------------------------

func (s *Store) PurgeOldRequests(cutoff time.Time) (int64, error) {
	tx, err := s.db.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM attempts WHERE request_id IN (SELECT id FROM requests WHERE ts < ?)`, cutoff.UnixMilli()); err != nil {
		return 0, err
	}
	res, err := tx.Exec(`DELETE FROM requests WHERE ts < ?`, cutoff.UnixMilli())
	if err != nil {
		return 0, err
	}
	n, _ := res.RowsAffected()
	return n, tx.Commit()
}

func (s *Store) PurgeContentLogs() {
	_, _ = s.db.Exec(`DELETE FROM content_logs WHERE expires_at<=?`, nowMS())
}

func (s *Store) SaveContent(requestID, sessionID, personID string, reqBody, respBody []byte, ttl time.Duration) error {
	_, err := s.db.Exec(`INSERT OR REPLACE INTO content_logs (request_id,session_id,person_id,ts,request_body,response_body,expires_at)
 VALUES (?,?,?,?,?,?,?)`, requestID, sessionID, personID, nowMS(), reqBody, respBody, time.Now().Add(ttl).UnixMilli())
	return err
}

func (s *Store) GetContent(requestID string) ([]byte, []byte, error) {
	var req, resp []byte
	err := s.db.QueryRow(`SELECT request_body,response_body FROM content_logs WHERE request_id=?`, requestID).Scan(&req, &resp)
	return req, resp, err
}

// --- rule versions -------------------------------------------------------

func (s *Store) SaveRules(body, note string) error {
	_, err := s.db.Exec(`INSERT INTO rules_versions (body,note,created_at) VALUES (?,?,?)`, body, note, nowMS())
	return err
}

type RuleVersion struct {
	ID        int64     `json:"id"`
	Body      string    `json:"body"`
	Note      string    `json:"note"`
	CreatedAt time.Time `json:"created_at"`
}

func (s *Store) ListRules() ([]RuleVersion, error) {
	rows, err := s.db.Query(`SELECT id,body,note,created_at FROM rules_versions ORDER BY id DESC LIMIT 100`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []RuleVersion
	for rows.Next() {
		var v RuleVersion
		var ts int64
		if err := rows.Scan(&v.ID, &v.Body, &v.Note, &ts); err != nil {
			return nil, err
		}
		v.CreatedAt = time.UnixMilli(ts)
		out = append(out, v)
	}
	return out, rows.Err()
}

// --- free candidates -----------------------------------------------------

func (s *Store) SaveCandidate(id, payload, status, source string) error {
	_, err := s.db.Exec(`INSERT INTO free_candidates (id,payload,status,source_url,created_at) VALUES (?,?,?,?,?)
 ON CONFLICT(id) DO UPDATE SET payload=excluded.payload,status=excluded.status,source_url=excluded.source_url`,
		id, payload, status, source, nowMS())
	return err
}

func (s *Store) ListCandidates() ([]json.RawMessage, error) {
	rows, err := s.db.Query(`SELECT payload FROM free_candidates ORDER BY created_at DESC LIMIT 500`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []json.RawMessage
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	return out, rows.Err()
}

func (s *Store) SetCandidateStatus(id, status string) error {
	_, err := s.db.Exec(`UPDATE free_candidates SET status=? WHERE id=?`, status, id)
	return err
}

func (s *Store) Meta(key string) (string, bool, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM settings_meta WHERE key=?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return v, err == nil, err
}

func (s *Store) DeleteMeta(key string) error {
	_, err := s.db.Exec(`DELETE FROM settings_meta WHERE key=?`, key)
	return err
}

func (s *Store) SetMeta(key, value string) error {
	_, err := s.db.Exec(`INSERT INTO settings_meta (key,value,updated_at) VALUES (?,?,?)
 ON CONFLICT(key) DO UPDATE SET value=excluded.value,updated_at=excluded.updated_at`, key, value, nowMS())
	return err
}
