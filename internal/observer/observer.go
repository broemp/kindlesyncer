package observer

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"time"
	"unicode/utf16"

	"kindlesyncer/internal/config"
	_ "modernc.org/sqlite"
)

type PollFunc func(context.Context, config.BookMapping) map[string]any
type Source struct {
	Value      any     `json:"value"`
	ObservedAt *string `json:"observed_at"`
	Stale      bool    `json:"stale"`
	Error      *string `json:"error"`
}
type Book struct {
	ID             string            `json:"id"`
	ASIN           string            `json:"asin"`
	KosyncDocument string            `json:"kosync_document"`
	Sources        map[string]Source `json:"sources"`
}
type Status struct {
	BookCount     int     `json:"book_count"`
	Polling       bool    `json:"polling"`
	PollerAlive   bool    `json:"poller_alive"`
	LastPollError *string `json:"last_poll_error"`
}
type Observer struct {
	cfg            config.Config
	poll           PollFunc
	db             *sql.DB
	mu             sync.Mutex
	opMu           sync.RWMutex // mapping replacements serialize against reads and complete polls
	polling, alive bool
	last           *string
	cancel         context.CancelFunc
	done           chan struct{}
	wait           func(context.Context, time.Duration) bool
}

var storageErr = errors.New("storage unavailable")
var sources = []string{"kindle", "kosync"}

func New(cfg config.Config, poll PollFunc) (*Observer, error) {
	if poll == nil {
		return nil, errors.New("nil poll function")
	}
	cfg.Books = append([]config.BookMapping(nil), cfg.Books...)
	absolute, err := filepath.Abs(cfg.Database)
	if err != nil {
		return nil, storageErr
	}
	cfg.Database = absolute
	if err := os.MkdirAll(filepath.Dir(cfg.Database), 0700); err != nil {
		return nil, storageErr
	}
	f, err := os.OpenFile(cfg.Database, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err == nil {
		if f.Close() != nil {
			return nil, storageErr
		}
	} else if !os.IsExist(err) {
		return nil, storageErr
	}
	dsn := (&url.URL{Scheme: "file", Path: filepath.ToSlash(cfg.Database)}).String()
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, storageErr
	}
	db.SetMaxOpenConns(1)
	o := &Observer{cfg: cfg, poll: poll, db: db}
	ctx := context.Background()
	_, err = db.ExecContext(ctx, `CREATE TABLE IF NOT EXISTS observations (book_id TEXT NOT NULL, asin TEXT NOT NULL, document TEXT NOT NULL, source TEXT NOT NULL, value TEXT, observed_at TEXT, stale INTEGER NOT NULL, error TEXT, PRIMARY KEY(book_id, source))`)
	if err == nil {
		err = o.prune(ctx)
	}
	if err != nil {
		db.Close()
		return nil, storageErr
	}
	return o, nil
}
func (o *Observer) prune(ctx context.Context) error {
	rows, err := o.db.QueryContext(ctx, `SELECT DISTINCT book_id, asin, document FROM observations`)
	if err != nil {
		return err
	}
	current := map[string]config.BookMapping{}
	for _, b := range o.cfg.Books {
		current[b.ID] = b
	}
	remove := map[string]bool{}
	for rows.Next() {
		var id, a, d string
		if err = rows.Scan(&id, &a, &d); err != nil {
			break
		}
		b, ok := current[id]
		if !ok || b.ASIN != a || b.KosyncDocument != d {
			remove[id] = true
		}
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return err
	}
	tx, err := o.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id := range remove {
		if _, err = tx.ExecContext(ctx, `DELETE FROM observations WHERE book_id = ?`, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// asciiJSON matches Python's compact ensure_ascii representation for string bytes.
func asciiJSON(v any) ([]byte, error) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(v); err != nil {
		return nil, err
	}
	input := bytes.TrimSuffix(buf.Bytes(), []byte{'\n'})
	var out bytes.Buffer
	for _, r := range string(input) {
		if r < 0x7f {
			out.WriteRune(r)
		} else if r <= 0xffff {
			fmt.Fprintf(&out, `\u%04x`, r)
		} else {
			hi, lo := utf16.EncodeRune(r)
			fmt.Fprintf(&out, `\u%04x\u%04x`, hi, lo)
		}
	}
	return out.Bytes(), nil
}

func safePoll(ctx context.Context, p PollFunc, b config.BookMapping) (r map[string]any) {
	defer func() {
		if recover() != nil {
			r = nil
		}
	}()
	return p(ctx, b)
}
func (o *Observer) PollOnce(ctx context.Context) (bool, error) {
	o.opMu.RLock()
	defer o.opMu.RUnlock()
	o.mu.Lock()
	if o.polling {
		o.mu.Unlock()
		return false, nil
	}
	o.polling = true
	o.mu.Unlock()
	defer func() { o.mu.Lock(); o.polling = false; o.mu.Unlock() }()
	for _, b := range o.cfg.Books {
		if err := ctx.Err(); err != nil {
			return true, err
		}
		result := safePoll(ctx, o.poll, b)
		if err := ctx.Err(); err != nil {
			return true, err
		}
		tx, err := o.db.BeginTx(ctx, nil)
		if err != nil {
			return true, storageErr
		}
		for _, s := range sources {
			v, ok := result[s]
			data, e := asciiJSON(v)
			if !ok || e != nil || len(data) > 65536 {
				_, err = tx.ExecContext(ctx, `INSERT INTO observations VALUES (?, ?, ?, ?, NULL, NULL, 1, 'observation unavailable') ON CONFLICT(book_id, source) DO UPDATE SET value=CASE WHEN observations.asin=excluded.asin AND observations.document=excluded.document THEN observations.value ELSE NULL END, observed_at=CASE WHEN observations.asin=excluded.asin AND observations.document=excluded.document THEN observations.observed_at ELSE NULL END, asin=excluded.asin, document=excluded.document, stale=1, error='observation unavailable'`, b.ID, b.ASIN, b.KosyncDocument, s)
			} else {
				_, err = tx.ExecContext(ctx, `INSERT INTO observations VALUES (?, ?, ?, ?, ?, ?, 0, NULL) ON CONFLICT(book_id, source) DO UPDATE SET asin=excluded.asin, document=excluded.document, value=excluded.value, observed_at=excluded.observed_at, stale=0, error=NULL`, b.ID, b.ASIN, b.KosyncDocument, s, string(data), time.Now().UTC().Format(time.RFC3339Nano))
			}
			if err != nil {
				break
			}
		}
		if err != nil {
			tx.Rollback()
			if ctx.Err() != nil {
				return true, ctx.Err()
			}
			return true, storageErr
		}
		if err = tx.Commit(); err != nil {
			if ctx.Err() != nil {
				return true, ctx.Err()
			}
			return true, storageErr
		}
	}
	return true, nil
}
func (o *Observer) Books(ctx context.Context) ([]Book, error) {
	o.opMu.RLock()
	defer o.opMu.RUnlock()
	rows, err := o.db.QueryContext(ctx, `SELECT book_id, asin, document, source, value, observed_at, stale, error FROM observations`)
	if err != nil {
		return nil, storageErr
	}
	defer rows.Close()
	current := map[string]config.BookMapping{}
	for _, b := range o.cfg.Books {
		current[b.ID] = b
	}
	records := map[string]map[string]Source{}
	for rows.Next() {
		var id, asin, document, s string
		var value, at, er sql.NullString
		var stale bool
		if rows.Scan(&id, &asin, &document, &s, &value, &at, &stale, &er) != nil {
			return nil, storageErr
		}
		if b, ok := current[id]; !ok || b.ASIN != asin || b.KosyncDocument != document {
			continue
		}
		x := Source{Stale: stale}
		if value.Valid {
			decoder := json.NewDecoder(bytes.NewBufferString(value.String))
			decoder.UseNumber()
			if decoder.Decode(&x.Value) != nil {
				return nil, storageErr
			}
		}
		if at.Valid {
			x.ObservedAt = &at.String
		}
		if er.Valid {
			x.Error = &er.String
		}
		if records[id] == nil {
			records[id] = map[string]Source{}
		}
		records[id][s] = x
	}
	if rows.Err() != nil {
		return nil, storageErr
	}
	out := make([]Book, 0, len(o.cfg.Books))
	for _, b := range o.cfg.Books {
		x := Book{ID: b.ID, ASIN: b.ASIN, KosyncDocument: b.KosyncDocument, Sources: map[string]Source{}}
		for _, s := range sources {
			v, ok := records[b.ID][s]
			if !ok {
				v.Stale = true
			}
			x.Sources[s] = v
		}
		out = append(out, x)
	}
	return out, nil
}
func (o *Observer) Status() Status {
	o.opMu.RLock()
	defer o.opMu.RUnlock()
	o.mu.Lock()
	defer o.mu.Unlock()
	var last *string
	if o.last != nil {
		x := *o.last
		last = &x
	}
	return Status{len(o.cfg.Books), o.polling, o.alive, last}
}
func (o *Observer) Start(ctx context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.alive {
		return errors.New("poller already running")
	}
	if o.cfg.IntervalSeconds <= 0 {
		return errors.New("invalid interval")
	}
	ctx, cancel := context.WithCancel(ctx)
	o.cancel = cancel
	o.done = make(chan struct{})
	done := o.done
	o.alive = true
	go func() {
		defer func() { o.mu.Lock(); o.alive = false; o.mu.Unlock(); close(done) }()
		for ctx.Err() == nil {
			ran, err := o.PollOnce(ctx)
			if ctx.Err() != nil {
				return
			}
			if ran {
				o.mu.Lock()
				if err != nil {
					x := "storage unavailable"
					o.last = &x
				} else {
					o.last = nil
				}
				o.mu.Unlock()
			}
			wait := o.wait
			if wait == nil {
				wait = waitInterval
			}
			if !wait(ctx, time.Duration(o.cfg.IntervalSeconds)*time.Second) {
				return
			}
		}
	}()
	return nil
}
func waitInterval(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

func (o *Observer) Stop() {
	o.mu.Lock()
	cancel, done := o.cancel, o.done
	o.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		<-done
	}
}
func (o *Observer) Close() error {
	o.Stop()
	if err := o.db.Close(); err != nil {
		return fmt.Errorf("%w", storageErr)
	}
	return nil
}
