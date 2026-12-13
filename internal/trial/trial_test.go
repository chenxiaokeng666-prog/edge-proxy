package trial

import (
	"fmt"
	"math"
	"strings"
	"testing"
	"time"
)

var testStart = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

func startTestTrial(t *testing.T, sharePercent int) *Run {
	t.Helper()
	run, err := Start(Definition{
		Domain:            "app.example.com",
		CurrentBackendIDs: []string{"v1"},
		TrialBackendIDs:   []string{"v2"},
		SharePercent:      sharePercent,
		Duration:          time.Hour,
	}, testStart)
	if err != nil {
		t.Fatalf("start trial: %v", err)
	}
	return run
}

func TestStartRejectsInvalidDefinitions(t *testing.T) {
	valid := Definition{
		CurrentBackendIDs: []string{"a", "b"},
		TrialBackendIDs:   []string{"c"},
		SharePercent:      5,
		Duration:          time.Hour,
	}
	if _, err := Start(valid, testStart); err != nil {
		t.Fatalf("valid definition rejected: %v", err)
	}

	tests := map[string]struct {
		change    func(*Definition)
		wantError string
	}{
		"no share":            {func(d *Definition) { d.SharePercent = 0 }, "share"},
		"share above half":    {func(d *Definition) { d.SharePercent = 51 }, "share"},
		"no duration":         {func(d *Definition) { d.Duration = 0 }, "duration"},
		"duration too long":   {func(d *Definition) { d.Duration = MaxDuration + 1 }, "duration"},
		"no backends":         {func(d *Definition) { d.TrialBackendIDs = nil }, "must define backends"},
		"repeated backend":    {func(d *Definition) { d.TrialBackendIDs = []string{"c", "c"} }, "twice"},
		"same in other order": {func(d *Definition) { d.TrialBackendIDs = []string{"b", "a"} }, "same"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			definition := valid
			tt.change(&definition)
			if _, err := Start(definition, testStart); err == nil || !strings.Contains(err.Error(), tt.wantError) {
				t.Errorf("error = %v, want it to contain %q", err, tt.wantError)
			}
		})
	}
}

func TestAssignSelectsRequestedShare(t *testing.T) {
	const clients = 50_000
	for _, share := range []int{1, 5, 50} {
		run := startTestTrial(t, share)
		selected := 0
		for i := range clients {
			if run.Assign(fmt.Sprintf("10.%d.%d.%d", i>>16, i>>8&255, i&255)).Side == Trial {
				selected++
			}
		}
		// Five standard deviations, so that a random trial ID does not fail it.
		p := float64(share) / 100
		tolerance := 5 * math.Sqrt(p*(1-p)/clients)
		if got := float64(selected) / clients; math.Abs(got-p) > tolerance {
			t.Errorf("share %d%%: selected %.2f%% of clients", share, got*100)
		}
	}
}

func TestAssignIsStableWithinTrialOnly(t *testing.T) {
	first, second := startTestTrial(t, 50), startTestTrial(t, 50)
	moved := 0
	for i := range 1000 {
		client := fmt.Sprintf("10.0.%d.%d", i>>8, i&255)
		assignment := first.Assign(client)
		if again := first.Assign(client); again != assignment {
			t.Fatalf("client %s was assigned %+v, then %+v", client, assignment, again)
		}
		if assignment.Side != second.Assign(client).Side {
			moved++
		}
	}
	if moved < 300 || moved > 700 {
		t.Errorf("%d of 1000 clients are on another side in another trial, want about half", moved)
	}
}

func TestAssignRecognizesClientByStableAddressPart(t *testing.T) {
	run := startTestTrial(t, 50)
	tests := []struct {
		name, a, b string
		same       bool
	}{
		{"IPv6 device with a new address", "2001:db8:1:2::1", "2001:db8:1:2:aaaa:bbbb:cccc:dddd", true},
		{"other IPv6 network", "2001:db8:1:2::1", "2001:db8:1:3::1", false},
		{"IPv4 written as IPv6", "192.0.2.1", "::ffff:192.0.2.1", true},
		{"other IPv4 address", "192.0.2.1", "192.0.2.2", false},
		{"not an address", "unix", "unix", true},
	}
	for _, tt := range tests {
		if same := run.Assign(tt.a).client == run.Assign(tt.b).client; same != tt.same {
			t.Errorf("%s: same client = %t, want %t", tt.name, same, tt.same)
		}
	}
}

func TestTrialExpires(t *testing.T) {
	run := startTestTrial(t, 5)
	if end := run.Ended(testStart.Add(time.Hour - 1)); end != nil {
		t.Fatalf("ended early: %+v", end)
	}
	end := run.Ended(testStart.Add(3 * time.Hour))
	if end == nil || end.Reason != Expired || !end.At.Equal(testStart.Add(time.Hour)) {
		t.Fatalf("end = %+v, want expired after one hour", end)
	}
	if !run.CanKeep(testStart.Add(3 * time.Hour)) {
		t.Error("an expired trial cannot be kept")
	}
}

func TestFinishKeepsDecisiveReason(t *testing.T) {
	tests := []struct {
		reasons     []EndReason
		want        EndReason
		wantCanKeep bool
	}{
		{[]EndReason{Stopped, ConfigChanged}, Stopped, false},
		{[]EndReason{ShareExceeded, Stopped}, ShareExceeded, false},
		{[]EndReason{ConfigChanged, Expired}, ConfigChanged, false},
		{[]EndReason{Expired, Stopped}, Expired, true},
		{[]EndReason{Expired, ConfigChanged}, ConfigChanged, false},
		{[]EndReason{Expired, Kept, ConfigChanged}, Kept, false},
		// The configuration was already saved when the share was exceeded.
		{[]EndReason{ShareExceeded, Kept}, Kept, false},
	}
	for _, tt := range tests {
		run := startTestTrial(t, 5)
		for _, reason := range tt.reasons {
			run.Finish(reason, testStart)
		}
		if end := run.Ended(testStart); end.Reason != tt.want {
			t.Errorf("%v: reason = %s, want %s", tt.reasons, end.Reason, tt.want)
		}
		if got := run.CanKeep(testStart); got != tt.wantCanKeep {
			t.Errorf("%v: can keep = %t, want %t", tt.reasons, got, tt.wantCanKeep)
		}
	}
}
