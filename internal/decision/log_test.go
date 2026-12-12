package decision

import (
	"fmt"
	"strings"
	"sync"
	"testing"
	"unicode/utf8"
)

func requestIDs(decisions []*Decision) string {
	ids := make([]string, 0, len(decisions))
	for _, d := range decisions {
		ids = append(ids, d.RequestID)
	}
	return strings.Join(ids, " ")
}

func TestLogReturnsNewestMatchingDecisionsFirst(t *testing.T) {
	log := NewLog()
	log.Add(Decision{RequestID: "1", Host: "a.local", BackendID: "x"})
	log.Add(Decision{RequestID: "2", Host: "b.local", BackendID: "x"})
	log.Add(Decision{RequestID: "3", Host: "a.local", BackendID: "y"})
	log.Add(Decision{RequestID: "4", Host: "a.local", BackendID: "x"})

	tests := []struct {
		filter Filter
		limit  int
		want   string
	}{
		{limit: 10, want: "4 3 2 1"},
		{limit: 2, want: "4 3"},
		{filter: Filter{Host: "A.LOCAL"}, limit: 2, want: "4 3"},
		{filter: Filter{BackendID: "x"}, limit: 10, want: "4 2 1"},
		{filter: Filter{Host: "a.local", BackendID: "y"}, limit: 10, want: "3"},
		{filter: Filter{Host: "other"}, limit: 10, want: ""},
	}
	for _, tt := range tests {
		if got := requestIDs(log.Recent(tt.filter, tt.limit)); got != tt.want {
			t.Errorf("Recent(%+v, %d) = %q, want %q", tt.filter, tt.limit, got, tt.want)
		}
	}
}

func TestLogOverwritesOldestDecisions(t *testing.T) {
	log := NewLog()
	for i := range Capacity + 5 {
		log.Add(Decision{RequestID: fmt.Sprint(i)})
	}
	got := log.Recent(Filter{}, Capacity*2)
	if len(got) != Capacity {
		t.Fatalf("kept %d decisions, want %d", len(got), Capacity)
	}
	if newest, oldest := got[0].RequestID, got[Capacity-1].RequestID; newest != fmt.Sprint(Capacity+4) || oldest != "5" {
		t.Errorf("newest = %s, oldest = %s", newest, oldest)
	}
}

func TestLogSanitizesClientText(t *testing.T) {
	log := NewLog()
	log.Add(Decision{RequestID: "bad\xff" + strings.Repeat("ż", 1000), Method: strings.Repeat("M", 1000)})
	got := log.Recent(Filter{}, 1)[0]
	if !utf8.ValidString(got.RequestID) || len(got.RequestID) > maxClientText || !strings.HasPrefix(got.RequestID, "bad?") {
		t.Errorf("request ID = %q", got.RequestID)
	}
	if len(got.Method) != maxClientText {
		t.Errorf("method has %d bytes, want %d", len(got.Method), maxClientText)
	}
}

func TestLogSupportsConcurrentUse(t *testing.T) {
	log := NewLog()
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			for range 2 * Capacity {
				log.Add(Decision{RequestID: "id"})
			}
		})
	}
	for range 100 {
		for _, d := range log.Recent(Filter{}, Capacity) {
			if d.RequestID != "id" {
				t.Fatalf("incomplete decision %+v", d)
			}
		}
	}
	wg.Wait()
}
