package sdcpb

import (
	"cmp"
	"fmt"
	"regexp"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	logf "github.com/sdcio/logger"
)

const (
	patternIdleTTL       = 30 * time.Minute
	patternSweepInterval = time.Minute
	patternCacheMax      = 10000
)

// compiledPatternEntry is the outcome of compiling a pattern text. The error
// is cached as well, so that an invalid pattern is neither recompiled nor
// logged again on every call.
type compiledPatternEntry struct {
	re       *regexp.Regexp
	err      error
	lastUsed atomic.Int64 // clock second of the latest lookup
}

// patternStore caches compiled patterns by pattern text, shared by all callers
// in the process. Entries unused for idleTTL are swept from the lookup path at
// most once per sweepInterval; no background goroutine runs. Holding more than
// maxEntries evicts the longest-idle entries down to 90% of maxEntries. A
// dropped entry is recompiled on its next lookup.
type patternStore struct {
	entries   sync.Map // map[string]*compiledPatternEntry
	size      atomic.Int64
	lastSweep atomic.Int64
	evictMu   sync.Mutex

	idleTTL       int64 // seconds
	sweepInterval int64 // seconds
	maxEntries    int64
	now           func() int64 // monotonic clock in seconds
}

func newPatternStore(idleTTL, sweepInterval time.Duration, maxEntries int, now func() int64) *patternStore {
	s := &patternStore{
		idleTTL:       int64(idleTTL / time.Second),
		sweepInterval: int64(sweepInterval / time.Second),
		maxEntries:    int64(maxEntries),
		now:           now,
	}
	s.lastSweep.Store(now())
	return s
}

var processStart = time.Now()

func monotonicSeconds() int64 {
	return int64(time.Since(processStart) / time.Second)
}

var patternCache = newPatternStore(patternIdleTTL, patternSweepInterval, patternCacheMax, monotonicSeconds)

// compiledPattern returns the compiled pattern for the given pattern text,
// compiling and caching it on first use.
func compiledPattern(patternText string) (*regexp.Regexp, error) {
	return patternCache.get(patternText)
}

func (s *patternStore) get(patternText string) (*regexp.Regexp, error) {
	now := s.now()
	if v, ok := s.entries.Load(patternText); ok {
		e := v.(*compiledPatternEntry)
		// Skipping same-second writes keeps hits from contending on the entry.
		if e.lastUsed.Load() != now {
			e.lastUsed.Store(now)
		}
		s.maybeSweep(now)
		return e.re, e.err
	}

	// The set of metacharacters is not the same between XML schema and perl/python/go REs.
	// XML: .\?*+{}()[] (https://www.w3.org/TR/xmlschema-2/#dt-metac)
	// Go:  \.+*?()|[]{}^$ (go/libexec/src/regexp/regexp.go:714)
	// we need therefore to escape some values
	// TODO check about '^'
	re, err := regexp.Compile(xmlRegexConvert(patternText))
	entry := &compiledPatternEntry{re: re}
	if err != nil {
		entry.err = fmt.Errorf("unable to compile regex: %w", err)
	}
	entry.lastUsed.Store(now)

	actual, loaded := s.entries.LoadOrStore(patternText, entry)
	if !loaded {
		if err != nil {
			logf.DefaultLogger.Error(err, "unable to compile regex", "pattern", patternText)
		}
		if s.size.Add(1) > s.maxEntries {
			s.evictOverflow()
		}
	}
	s.maybeSweep(now)
	e := actual.(*compiledPatternEntry)
	return e.re, e.err
}

// maybeSweep drops entries idle for longer than idleTTL. Only the caller that
// wins the sweepInterval slot sweeps; everyone else returns immediately.
func (s *patternStore) maybeSweep(now int64) {
	last := s.lastSweep.Load()
	if now-last < s.sweepInterval || !s.lastSweep.CompareAndSwap(last, now) {
		return
	}
	s.entries.Range(func(k, v any) bool {
		if now-v.(*compiledPatternEntry).lastUsed.Load() > s.idleTTL {
			s.remove(k, v)
		}
		return true
	})
}

// evictOverflow drops the longest-idle entries until at most 90% of
// maxEntries remain. Concurrent callers skip while one eviction runs.
func (s *patternStore) evictOverflow() {
	if !s.evictMu.TryLock() {
		return
	}
	defer s.evictMu.Unlock()

	type candidate struct {
		k, v     any
		lastUsed int64
	}
	var all []candidate
	s.entries.Range(func(k, v any) bool {
		all = append(all, candidate{k, v, v.(*compiledPatternEntry).lastUsed.Load()})
		return true
	})
	excess := len(all) - int(s.maxEntries*9/10)
	if excess <= 0 {
		return
	}
	slices.SortFunc(all, func(a, b candidate) int { return cmp.Compare(a.lastUsed, b.lastUsed) })
	for _, c := range all[:excess] {
		s.remove(c.k, c.v)
	}
}

// remove deletes k only while it still maps to v, so an entry stored again
// concurrently is kept.
func (s *patternStore) remove(k, v any) {
	if s.entries.CompareAndDelete(k, v) {
		s.size.Add(-1)
	}
}

func (s *patternStore) len() int {
	return int(s.size.Load())
}
