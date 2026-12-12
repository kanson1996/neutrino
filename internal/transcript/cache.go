package transcript

import (
	"hash/fnv"
	"io"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/kanson1996/neutrino/internal/i18n"
	"github.com/kanson1996/neutrino/internal/protocol"
)

const (
	defaultCacheEntries  = 8
	headFingerprintBytes = 4096
	tailFingerprintBytes = 512
)

// Cache keeps parsed transcripts in memory and appends only the bytes written
// since the previous call. Claude streams replies by appending JSONL records,
// so re-reading a multi-megabyte transcript every poll is wasted work. Entries
// are bounded with a small LRU; a truncated or replaced file falls back to a
// full parse.
type Cache struct {
	mu      sync.Mutex
	entries map[string]*cacheEntry
	max     int
	tick    uint64
	lang    string
}

type cacheEntry struct {
	mu      sync.Mutex
	lang    string
	sess    *Session
	state   *parseState
	info    os.FileInfo
	size    int64
	mtime   time.Time
	offset  int64
	headLen int
	headSum uint64
	tailLen int
	tailSum uint64

	lastUsed   uint64 // guarded by Cache.mu
	fullParses int    // guarded by cacheEntry.mu; used by tests
}

func NewCache(max int) *Cache {
	if max <= 0 {
		max = defaultCacheEntries
	}
	return &Cache{entries: map[string]*cacheEntry{}, max: max, lang: i18n.EN}
}

// SetLang changes the language used for fallback session titles. Cached entries
// update their fallback title on the next read.
func (c *Cache) SetLang(lang string) {
	l := i18n.Normalize(lang)
	if l == "" {
		l = i18n.EN
	}
	c.mu.Lock()
	c.lang = l
	c.mu.Unlock()
}

func (c *Cache) get(path string) (*cacheEntry, error) {
	c.mu.Lock()
	e := c.entries[path]
	if e == nil {
		e = &cacheEntry{}
		c.entries[path] = e
	}
	c.tick++
	e.lastUsed = c.tick
	c.evictLocked()
	lang := c.lang
	if lang == "" {
		lang = i18n.EN
	}
	c.mu.Unlock()

	if err := e.refresh(path, lang); err != nil {
		c.mu.Lock()
		if c.entries[path] == e {
			delete(c.entries, path)
		}
		c.mu.Unlock()
		return nil, err
	}
	return e, nil
}

func (c *Cache) evictLocked() {
	for len(c.entries) > c.max {
		var oldestKey string
		var oldest *cacheEntry
		for key, e := range c.entries {
			if oldest == nil || e.lastUsed < oldest.lastUsed {
				oldestKey, oldest = key, e
			}
		}
		delete(c.entries, oldestKey)
	}
}

// Messages returns a copy of the last limit messages, or all when limit <= 0.
func (c *Cache) Messages(path string, limit int) ([]protocol.Message, error) {
	e, err := c.get(path)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	msgs := e.sess.Messages
	if limit > 0 && len(msgs) > limit {
		msgs = msgs[len(msgs)-limit:]
	}
	return cloneMessages(msgs), nil
}

// Session returns a snapshot of the parsed transcript. Daily-report digests use
// it so collecting facts for many sessions reuses the incremental cache instead
// of reparsing every file from disk. The snapshot is deep-copied and safe to
// read after the cache entry is refreshed or evicted.
func (c *Cache) Session(path string) (*Session, error) {
	e, err := c.get(path)
	if err != nil {
		return nil, err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return &Session{Meta: e.sess.Meta, Messages: cloneMessages(e.sess.Messages)}, nil
}

// LastAssistantText shares the parse cache with Messages, so hook handling and
// the chat poll do not each reparse the whole file.
func (c *Cache) LastAssistantText(path string) (string, error) {
	e, err := c.get(path)
	if err != nil {
		return "", err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for i := len(e.sess.Messages) - 1; i >= 0; i-- {
		if e.sess.Messages[i].Role != "assistant" {
			continue
		}
		for _, b := range e.sess.Messages[i].Blocks {
			if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
				return b.Text, nil
			}
		}
	}
	return "", nil
}

func (e *cacheEntry) refresh(path, lang string) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.setLangLocked(lang)

	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}

	full := func() error {
		sess, state, offset, err := parseAll(f, st, path, lang)
		if err != nil {
			return err
		}
		e.sess, e.state, e.offset = sess, state, offset
		e.info = st
		e.size = st.Size()
		e.mtime = st.ModTime()
		e.fullParses++
		e.setHead(f, st.Size())
		e.setTail(f, offset)
		return nil
	}

	if e.sess == nil || e.info == nil || !os.SameFile(e.info, st) {
		return full()
	}
	// A shorter file means truncation (or a partial tail was rolled back).
	// Reparse from scratch rather than append stale state.
	if st.Size() < e.size {
		return full()
	}
	if st.Size() == e.size && st.ModTime().Equal(e.mtime) {
		return nil
	}
	// mtime changed or the size grew: verify that the already-consumed prefix
	// still matches before appending. This catches in-place rewrites/reversions
	// that keep the same length.
	if !e.fingerprintOK(f, st.Size()) {
		return full()
	}
	if st.Size() == e.offset {
		e.info = st
		e.size = st.Size()
		e.mtime = st.ModTime()
		return nil
	}

	sr := io.NewSectionReader(f, e.offset, st.Size()-e.offset)
	consumed, err := scanCompleteLines(sr, func(line []byte) {
		e.sess.applyLine(line, e.state)
	})
	if err != nil {
		// Keep the previous offset/size/mtime untouched and let Cache.get drop
		// this entry, so the next call retries from a clean full parse instead
		// of treating the error as EOF and freezing the transcript.
		return err
	}
	e.offset += consumed
	e.sess.finalize(e.state, lang)
	e.info = st
	e.size = st.Size()
	e.mtime = st.ModTime()
	if consumed > 0 {
		e.setTail(f, e.offset)
	}
	return nil
}

// setLangLocked regenerates a fallback title after the language changes,
// without reparsing the transcript.
func (e *cacheEntry) setLangLocked(lang string) {
	lang = i18n.Normalize(lang)
	if lang == "" {
		lang = i18n.EN
	}
	if e.lang == lang {
		return
	}
	e.lang = lang
	if e.sess != nil && e.state != nil && e.state.titleFallback {
		e.sess.Meta.Title = ""
		e.sess.finalize(e.state, lang)
	}
}

func (e *cacheEntry) setHead(f *os.File, size int64) {
	n := int64(headFingerprintBytes)
	if size < n {
		n = size
	}
	if n <= 0 {
		e.headLen, e.headSum = 0, 0
		return
	}
	sum, err := hashSection(f, 0, n)
	if err != nil {
		e.headLen, e.headSum = 0, 0
		return
	}
	e.headLen, e.headSum = int(n), sum
}

func (e *cacheEntry) setTail(f *os.File, offset int64) {
	n := int64(tailFingerprintBytes)
	if offset < n {
		n = offset
	}
	if n <= 0 {
		e.tailLen, e.tailSum = 0, 0
		return
	}
	sum, err := hashSection(f, offset-n, n)
	if err != nil {
		e.tailLen, e.tailSum = 0, 0
		return
	}
	e.tailLen, e.tailSum = int(n), sum
}

func (e *cacheEntry) fingerprintOK(f *os.File, size int64) bool {
	if e.headLen > 0 {
		if size < int64(e.headLen) {
			return false
		}
		sum, err := hashSection(f, 0, int64(e.headLen))
		if err != nil || sum != e.headSum {
			return false
		}
	}
	if e.tailLen > 0 {
		if size < e.offset {
			return false
		}
		sum, err := hashSection(f, e.offset-int64(e.tailLen), int64(e.tailLen))
		if err != nil || sum != e.tailSum {
			return false
		}
	}
	return true
}

func hashSection(f *os.File, start, length int64) (uint64, error) {
	h := fnv.New64a()
	if _, err := io.Copy(h, io.NewSectionReader(f, start, length)); err != nil {
		return 0, err
	}
	return h.Sum64(), nil
}

func cloneMessages(messages []protocol.Message) []protocol.Message {
	if messages == nil {
		return nil
	}
	out := make([]protocol.Message, len(messages))
	for i, msg := range messages {
		out[i] = msg
		if msg.Blocks != nil {
			out[i].Blocks = make([]protocol.Block, len(msg.Blocks))
			copy(out[i].Blocks, msg.Blocks)
			for j := range msg.Blocks {
				if msg.Blocks[j].Input != nil {
					out[i].Blocks[j].Input = append([]byte(nil), msg.Blocks[j].Input...)
				}
			}
		}
	}
	return out
}

// Parses reports how many full parses the cache has performed for path. Callers
// use it to confirm that repeated reads (for example daily-report digests)
// reuse the incremental cache instead of re-reading the file.
func (c *Cache) Parses(path string) int {
	c.mu.Lock()
	e := c.entries[path]
	c.mu.Unlock()
	if e == nil {
		return 0
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.fullParses
}

// entryStats exposes cache internals to package tests without exporting them.
func (c *Cache) entryStats(path string) (fullParses int, offset, size int64) {
	c.mu.Lock()
	e := c.entries[path]
	c.mu.Unlock()
	if e == nil {
		return 0, 0, 0
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.fullParses, e.offset, e.size
}
