package store

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	bolt "go.etcd.io/bbolt"

	"github.com/kanson1996/neutrino/internal/protocol"
)

var (
	bucketNodes         = []byte("nodes")
	bucketSessions      = []byte("sessions")
	bucketNotifications = []byte("notifications")
	bucketPush          = []byte("push_subs")
	bucketReports       = []byte("reports")
	bucketCodes         = []byte("enroll_codes")
	bucketSettings      = []byte("settings")
)

type NodeRecord struct {
	ID         string           `json:"id"`
	Name       string           `json:"name"`
	Hostname   string           `json:"hostname"`
	OS         string           `json:"os"`
	Arch       string           `json:"arch"`
	Version    string           `json:"version"`
	AutoUpdate bool             `json:"auto_update,omitempty"`
	TokenHash  string           `json:"token_hash"`
	LastSeen   int64            `json:"last_seen"`
	Metrics    protocol.Metrics `json:"metrics"`
	CreatedAt  int64            `json:"created_at"`
}

type PushSubscription struct {
	ID        string `json:"id"`
	Endpoint  string `json:"endpoint"`
	P256DH    string `json:"p256dh"`
	Auth      string `json:"auth"`
	CreatedAt int64  `json:"created_at"`
}

type Report struct {
	Date      string `json:"date"`
	Markdown  string `json:"markdown"`
	CreatedAt int64  `json:"created_at"`
	// GeneratedBy is the node name/id whose Claude wrote the report; empty for
	// the facts-only draft.
	GeneratedBy string `json:"generated_by,omitempty"`
	Model       string `json:"model,omitempty"`
}

type ReportSettings struct {
	Template  string `json:"template"`
	Prompt    string `json:"prompt"`
	NodeID    string `json:"node_id"`
	Model     string `json:"model,omitempty"`
	UpdatedAt int64  `json:"updated_at"`
}

type Store struct {
	db *bolt.DB
}

func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	db, err := bolt.Open(path, 0o600, &bolt.Options{Timeout: 2 * time.Second})
	if err != nil {
		return nil, err
	}
	err = db.Update(func(tx *bolt.Tx) error {
		for _, name := range [][]byte{bucketNodes, bucketSessions, bucketNotifications, bucketPush, bucketReports, bucketCodes, bucketSettings} {
			if _, err := tx.CreateBucketIfNotExists(name); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		db.Close()
		return nil, err
	}
	return &Store{db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) PutNode(n *NodeRecord) error {
	return s.put(bucketNodes, []byte(n.ID), n)
}

func (s *Store) GetNode(id string) (*NodeRecord, error) {
	var n NodeRecord
	ok, err := s.get(bucketNodes, []byte(id), &n)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("node %s not found", id)
	}
	return &n, nil
}

func (s *Store) FindNodeByTokenHash(hash string) (*NodeRecord, error) {
	var found *NodeRecord
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketNodes).ForEach(func(k, v []byte) error {
			var n NodeRecord
			if json.Unmarshal(v, &n) == nil && n.TokenHash == hash {
				cp := n
				found = &cp
			}
			return nil
		})
	})
	return found, err
}

func (s *Store) ListNodes() ([]NodeRecord, error) {
	var out []NodeRecord
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketNodes).ForEach(func(k, v []byte) error {
			var n NodeRecord
			if err := json.Unmarshal(v, &n); err != nil {
				return err
			}
			out = append(out, n)
			return nil
		})
	})
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, err
}

func (s *Store) DeleteNode(id string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		if err := tx.Bucket(bucketNodes).Delete([]byte(id)); err != nil {
			return err
		}
		prefix := []byte(id + "/")
		c := tx.Bucket(bucketSessions).Cursor()
		for k, _ := c.Seek(prefix); k != nil && strings.HasPrefix(string(k), string(prefix)); k, _ = c.Next() {
			if err := c.Delete(); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) PutSession(sess protocol.SessionInfo) error {
	return s.PutSessions([]protocol.SessionInfo{sess})
}

// PutSessions writes all session records in one bbolt transaction. The hub
// refreshes a node's whole session list on every poll; committing them one by
// one forced an fsync per session.
func (s *Store) PutSessions(sessions []protocol.SessionInfo) error {
	if len(sessions) == 0 {
		return nil
	}
	for _, sess := range sessions {
		if sess.NodeID == "" {
			return fmt.Errorf("session node id is required")
		}
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketSessions)
		for _, sess := range sessions {
			raw, err := json.Marshal(sess)
			if err != nil {
				return err
			}
			if err := b.Put([]byte(sess.NodeID+"/"+sess.ID), raw); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) ListSessions(nodeID string) ([]protocol.SessionInfo, error) {
	var out []protocol.SessionInfo
	prefix := []byte(nodeID + "/")
	err := s.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bucketSessions).Cursor()
		for k, v := c.Seek(prefix); k != nil && strings.HasPrefix(string(k), string(prefix)); k, v = c.Next() {
			var sess protocol.SessionInfo
			if err := json.Unmarshal(v, &sess); err != nil {
				return err
			}
			out = append(out, sess)
		}
		return nil
	})
	sort.Slice(out, func(i, j int) bool { return out[i].LastActive > out[j].LastActive })
	return out, err
}

func (s *Store) AllSessions() ([]protocol.SessionInfo, error) {
	var out []protocol.SessionInfo
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketSessions).ForEach(func(k, v []byte) error {
			var sess protocol.SessionInfo
			if err := json.Unmarshal(v, &sess); err != nil {
				return err
			}
			out = append(out, sess)
			return nil
		})
	})
	sort.Slice(out, func(i, j int) bool { return out[i].LastActive > out[j].LastActive })
	return out, err
}

func (s *Store) PutNotification(n *protocol.Notification) error {
	if n.ID == "" {
		n.ID = fmt.Sprintf("%d-%s", protocol.NowMillis(), "n")
	}
	if n.CreatedAt == 0 {
		n.CreatedAt = protocol.NowMillis()
	}
	key := fmt.Sprintf("%016d/%s", n.CreatedAt, n.ID)
	return s.put(bucketNotifications, []byte(key), n)
}

func (s *Store) ListNotifications(limit int) ([]protocol.Notification, error) {
	if limit <= 0 {
		limit = 100
	}
	var out []protocol.Notification
	err := s.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bucketNotifications).Cursor()
		for k, v := c.Last(); k != nil && len(out) < limit; k, v = c.Prev() {
			var n protocol.Notification
			if err := json.Unmarshal(v, &n); err != nil {
				return err
			}
			out = append(out, n)
		}
		return nil
	})
	return out, err
}

func (s *Store) UnreadCount() (int, error) {
	n := 0
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketNotifications).ForEach(func(k, v []byte) error {
			var note protocol.Notification
			if json.Unmarshal(v, &note) == nil && !note.Read {
				n++
			}
			return nil
		})
	})
	return n, err
}

func (s *Store) MarkNotificationRead(id string) error {
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketNotifications)
		c := b.Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			var n protocol.Notification
			if json.Unmarshal(v, &n) != nil || n.ID != id {
				continue
			}
			n.Read = true
			raw, _ := json.Marshal(n)
			return b.Put(k, raw)
		}
		return nil
	})
}

func (s *Store) RecentNotification(nodeID, sessionID, kind string, window time.Duration) (bool, error) {
	cutoff := time.Now().Add(-window).UnixMilli()
	found := false
	err := s.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bucketNotifications).Cursor()
		for k, v := c.Last(); k != nil; k, v = c.Prev() {
			var n protocol.Notification
			if json.Unmarshal(v, &n) != nil {
				continue
			}
			if n.CreatedAt < cutoff {
				break
			}
			if n.NodeID == nodeID && n.SessionID == sessionID && n.Kind == kind {
				found = true
				break
			}
		}
		return nil
	})
	return found, err
}

func (s *Store) SavePushSubscription(sub PushSubscription) error {
	if sub.ID == "" {
		sub.ID = sub.Endpoint
	}
	if sub.CreatedAt == 0 {
		sub.CreatedAt = protocol.NowMillis()
	}
	return s.put(bucketPush, []byte(sub.ID), sub)
}

func (s *Store) ListPushSubscriptions() ([]PushSubscription, error) {
	var out []PushSubscription
	err := s.db.View(func(tx *bolt.Tx) error {
		return tx.Bucket(bucketPush).ForEach(func(k, v []byte) error {
			var sub PushSubscription
			if err := json.Unmarshal(v, &sub); err != nil {
				return err
			}
			out = append(out, sub)
			return nil
		})
	})
	return out, err
}

func (s *Store) DeletePushSubscription(id string) error {
	return s.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(bucketPush).Delete([]byte(id)) })
}

func (s *Store) SaveReport(r Report) error {
	if r.CreatedAt == 0 {
		r.CreatedAt = protocol.NowMillis()
	}
	return s.put(bucketReports, []byte(r.Date), r)
}

func (s *Store) GetReport(date string) (*Report, error) {
	var r Report
	ok, err := s.get(bucketReports, []byte(date), &r)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("report %s not found", date)
	}
	return &r, nil
}

func (s *Store) ListReports(limit int) ([]Report, error) {
	if limit <= 0 {
		limit = 30
	}
	var out []Report
	err := s.db.View(func(tx *bolt.Tx) error {
		c := tx.Bucket(bucketReports).Cursor()
		for k, v := c.Last(); k != nil && len(out) < limit; k, v = c.Prev() {
			var r Report
			if err := json.Unmarshal(v, &r); err != nil {
				return err
			}
			out = append(out, r)
		}
		return nil
	})
	return out, err
}

func (s *Store) SaveReportSettings(rs ReportSettings) error {
	if rs.UpdatedAt == 0 {
		rs.UpdatedAt = protocol.NowMillis()
	}
	return s.put(bucketSettings, []byte("report"), rs)
}

func (s *Store) GetReportSettings() (ReportSettings, error) {
	var rs ReportSettings
	if _, err := s.get(bucketSettings, []byte("report"), &rs); err != nil {
		return ReportSettings{}, err
	}
	return rs, nil
}

// GetLang returns the stored UI/server language. Missing or empty values mean
// the default, English.
func (s *Store) GetLang() (string, error) {
	var lang string
	ok, err := s.get(bucketSettings, []byte("lang"), &lang)
	if err != nil {
		return "en", err
	}
	if !ok || lang == "" {
		return "en", nil
	}
	return lang, nil
}

// SetLang persists the UI/server language ("en" or "zh").
func (s *Store) SetLang(lang string) error {
	return s.put(bucketSettings, []byte("lang"), lang)
}

func (s *Store) SaveEnrollCode(codeHash string, expiry time.Time) error {
	now := time.Now()
	return s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketCodes)
		// Enrollment codes are one-time credentials. Drop expired ones on every
		// save so the bucket cannot grow without bound when codes are issued but
		// never used.
		c := b.Cursor()
		for k, v := c.First(); k != nil; k, v = c.Next() {
			exp, err := time.Parse(time.RFC3339, string(v))
			if err != nil || !now.Before(exp) {
				if err := c.Delete(); err != nil {
					return err
				}
			}
		}
		return b.Put([]byte(codeHash), []byte(expiry.UTC().Format(time.RFC3339)))
	})
}

// ConsumeEnrollCode deletes the code and reports whether it was valid.
func (s *Store) ConsumeEnrollCode(codeHash string) (bool, error) {
	valid := false
	err := s.db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(bucketCodes)
		v := b.Get([]byte(codeHash))
		if v == nil {
			return nil
		}
		exp, err := time.Parse(time.RFC3339, string(v))
		if err == nil && time.Now().Before(exp) {
			valid = true
		}
		return b.Delete([]byte(codeHash))
	})
	return valid, err
}

func (s *Store) put(bucket, key []byte, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error { return tx.Bucket(bucket).Put(key, raw) })
}

func (s *Store) get(bucket, key []byte, v any) (bool, error) {
	var raw []byte
	err := s.db.View(func(tx *bolt.Tx) error {
		if b := tx.Bucket(bucket).Get(key); b != nil {
			raw = append([]byte(nil), b...)
		}
		return nil
	})
	if err != nil || raw == nil {
		return false, err
	}
	return true, json.Unmarshal(raw, v)
}
