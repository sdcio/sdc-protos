package sdcpb

import (
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func stringType(patterns ...*SchemaPattern) *SchemaLeafType {
	return &SchemaLeafType{Type: "string", Patterns: patterns}
}

// usePatternStore installs a fresh production-configured store as the
// package cache for the duration of the test.
func usePatternStore(t *testing.T) {
	t.Helper()
	prev := patternCache
	patternCache = newPatternStore(patternIdleTTL, patternSweepInterval, patternCacheMax, monotonicSeconds)
	t.Cleanup(func() { patternCache = prev })
}

type fakeClock struct{ sec atomic.Int64 }

func (c *fakeClock) now() int64              { return c.sec.Load() }
func (c *fakeClock) advance(d time.Duration) { c.sec.Add(int64(d / time.Second)) }

func mustGet(t *testing.T, s *patternStore, text string) {
	t.Helper()
	if _, err := s.get(text); err != nil {
		t.Fatal(err)
	}
}

func cached(s *patternStore, text string) bool {
	_, ok := s.entries.Load(text)
	return ok
}

func TestPatternStoreIdleEviction(t *testing.T) {
	clk := &fakeClock{}
	s := newPatternStore(30*time.Minute, time.Minute, 100, clk.now)

	mustGet(t, s, `stale`)
	mustGet(t, s, `active`)
	for i := 0; i < 31; i++ {
		clk.advance(time.Minute)
		mustGet(t, s, `active`)
	}

	if cached(s, `stale`) {
		t.Fatal("expected idle entry to be swept")
	}
	if !cached(s, `active`) {
		t.Fatal("expected entry in use to stay cached")
	}
	if s.len() != 1 {
		t.Fatalf("size=%d, want 1", s.len())
	}
}

func TestPatternStoreSweepRateLimited(t *testing.T) {
	clk := &fakeClock{}
	s := newPatternStore(0, time.Minute, 100, clk.now)

	mustGet(t, s, `a`)
	clk.advance(30 * time.Second)
	mustGet(t, s, `b`)
	if !cached(s, `a`) {
		t.Fatal("expected no sweep before sweepInterval elapsed")
	}

	clk.advance(30 * time.Second)
	mustGet(t, s, `b`)
	if cached(s, `a`) {
		t.Fatal("expected sweep once sweepInterval elapsed")
	}
}

func TestPatternStoreHardLimit(t *testing.T) {
	clk := &fakeClock{}
	s := newPatternStore(time.Hour, time.Hour, 10, clk.now)

	for i := 0; i < 10; i++ {
		mustGet(t, s, fmt.Sprintf("p%d", i))
		clk.advance(time.Second)
	}
	if s.len() != 10 {
		t.Fatalf("size=%d, want 10 before overflow", s.len())
	}

	mustGet(t, s, `p10`)
	if s.len() != 9 {
		t.Fatalf("size=%d, want 9 after overflow eviction", s.len())
	}
	for _, evicted := range []string{"p0", "p1"} {
		if cached(s, evicted) {
			t.Fatalf("expected longest-idle %s to be evicted", evicted)
		}
	}
	if !cached(s, `p10`) {
		t.Fatal("expected newest entry to stay cached")
	}
}

func TestPatternStoreRecompilesAfterEviction(t *testing.T) {
	clk := &fakeClock{}
	s := newPatternStore(0, time.Second, 100, clk.now)

	re1, err := s.get(`[a-z]+`)
	if err != nil {
		t.Fatal(err)
	}
	clk.advance(2 * time.Second)
	mustGet(t, s, `other`)
	re2, err := s.get(`[a-z]+`)
	if err != nil {
		t.Fatal(err)
	}
	if re1 == re2 {
		t.Fatal("expected a fresh compile after eviction")
	}
	if !re2.MatchString("abc") {
		t.Fatal("recompiled pattern does not match")
	}
}

func TestCompiledPatternCacheHit(t *testing.T) {
	usePatternStore(t)
	re1, err := compiledPattern(`[a-z]+`)
	if err != nil {
		t.Fatal(err)
	}
	re2, err := compiledPattern(`[a-z]+`)
	if err != nil {
		t.Fatal(err)
	}
	if re1 != re2 {
		t.Fatal("expected the same compiled pattern on second lookup")
	}
}

func TestConvertStringPatterns(t *testing.T) {
	usePatternStore(t)
	tests := []struct {
		name     string
		value    string
		patterns []*SchemaPattern
		wantErr  bool
	}{
		{"no patterns", "anything", nil, false},
		{"match", "abc", []*SchemaPattern{{Pattern: `[a-z]+`}}, false},
		{"no match", "ABC", []*SchemaPattern{{Pattern: `[a-z]+`}}, true},
		{"inverted, matches so invalid", "abc", []*SchemaPattern{{Pattern: `[a-z]+`, Inverted: true}}, true},
		{"inverted, no match so valid", "ABC", []*SchemaPattern{{Pattern: `[a-z]+`, Inverted: true}}, false},
		{"anded, all match", "abc", []*SchemaPattern{{Pattern: `[a-z]+`}, {Pattern: `a.*`}}, false},
		{"anded, one fails", "abc", []*SchemaPattern{{Pattern: `[a-z]+`}, {Pattern: `x.*`}}, true},
		{"same pattern inverted and not, repeated", "abc", []*SchemaPattern{{Pattern: `[a-z]+`}, {Pattern: `[a-z]+`, Inverted: true}}, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// run twice: cold and warm cache must agree
			for i := 0; i < 2; i++ {
				_, err := ConvertString(tt.value, stringType(tt.patterns...))
				if (err != nil) != tt.wantErr {
					t.Fatalf("iteration %d: err=%v wantErr=%v", i, err, tt.wantErr)
				}
			}
		})
	}
}

func TestConvertStringInvalidPatternRepeated(t *testing.T) {
	usePatternStore(t)
	lst := stringType(&SchemaPattern{Pattern: `(unclosed`})
	var first string
	for i := 0; i < 3; i++ {
		_, err := ConvertString("x", lst)
		if err == nil {
			t.Fatal("expected error")
		}
		if !strings.HasPrefix(err.Error(), "unable to compile regex: ") {
			t.Fatalf("unexpected error text: %v", err)
		}
		if i == 0 {
			first = err.Error()
		} else if err.Error() != first {
			t.Fatalf("error changed: %q vs %q", err.Error(), first)
		}
	}
}

func TestConvertStringConcurrent(t *testing.T) {
	usePatternStore(t)
	lst := stringType(&SchemaPattern{Pattern: `[a-z]+`}, &SchemaPattern{Pattern: `(bad`})
	ok := stringType(&SchemaPattern{Pattern: `[a-z]+`})
	var wg sync.WaitGroup
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				if _, err := ConvertString("abc", ok); err != nil {
					t.Error(err)
					return
				}
				if _, err := ConvertString("abc", lst); err == nil {
					t.Error("expected error")
					return
				}
			}
		}()
	}
	wg.Wait()
}
