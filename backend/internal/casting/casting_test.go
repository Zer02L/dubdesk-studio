package casting

import "testing"

func TestDetectConflictsTable(t *testing.T) {
	actors := []Actor{
		{ID: "a1", Name: "Алексей"},
		{ID: "a2", Name: "Мария"},
	}
	chars := []Character{
		{ID: "c1", Name: "Spike", ActorID: "a1"},
		{ID: "c2", Name: "Asimov", ActorID: "a1"},
		{ID: "c3", Name: "Faye", ActorID: "a2"},
	}

	tests := []struct {
		name          string
		cues          []Cue
		wantConflicts int
		wantGapMs     int64
	}{
		{
			name: "tight switch <800ms between two different characters triggers conflict",
			cues: []Cue{
				{ID: "q1", CharacterID: "c1", StartMs: 1000, EndMs: 4000},
				{ID: "q2", CharacterID: "c2", StartMs: 4500, EndMs: 6000},
			},
			wantConflicts: 1,
			wantGapMs:     500,
		},
		{
			name: "overlap triggers negative gap conflict",
			cues: []Cue{
				{ID: "q1", CharacterID: "c1", StartMs: 1000, EndMs: 4000},
				{ID: "q2", CharacterID: "c2", StartMs: 3600, EndMs: 5500},
			},
			wantConflicts: 1,
			wantGapMs:     -400,
		},
		{
			name: "same character back-to-back is never a conflict",
			cues: []Cue{
				{ID: "q1", CharacterID: "c1", StartMs: 1000, EndMs: 4000},
				{ID: "q2", CharacterID: "c1", StartMs: 4100, EndMs: 6000},
			},
			wantConflicts: 0,
		},
		{
			name: "gap >= 800ms is safe",
			cues: []Cue{
				{ID: "q1", CharacterID: "c1", StartMs: 1000, EndMs: 4000},
				{ID: "q2", CharacterID: "c2", StartMs: 4800, EndMs: 6000},
			},
			wantConflicts: 0,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := DetectConflicts(tc.cues, chars, actors, ConflictMinGapMs)
			if len(got) != tc.wantConflicts {
				t.Fatalf("got %d conflicts, want %d: %+v", len(got), tc.wantConflicts, got)
			}
			if tc.wantConflicts > 0 && got[0].GapMs != tc.wantGapMs {
				t.Fatalf("got gap %d ms, want %d ms", got[0].GapMs, tc.wantGapMs)
			}
		})
	}
}

func TestComputeWorkloadsAndAutoBalance(t *testing.T) {
	actors := []Actor{
		{ID: "a1", Name: "Actor 1"},
		{ID: "a2", Name: "Actor 2"},
	}
	chars := []Character{
		{ID: "c1", Name: "Hero", ActorID: "a1"},
		{ID: "c2", Name: "Villain", ActorID: ""},
		{ID: "c3", Name: "Sidekick", ActorID: ""},
	}
	// Hero and Villain overlap closely; Sidekick is later.
	cues := []Cue{
		{ID: "1", CharacterID: "c1", StartMs: 1000, EndMs: 5000, Status: "recorded"},
		{ID: "2", CharacterID: "c2", StartMs: 5100, EndMs: 9100, Status: "pending"},
		{ID: "3", CharacterID: "c3", StartMs: 12000, EndMs: 14000, Status: "pending"},
	}

	report := ComputeWorkloads(cues, chars, actors)
	if report.UnassignedCueCount != 2 {
		t.Fatalf("expected 2 unassigned cues, got %d", report.UnassignedCueCount)
	}
	if report.Workloads[1].LoadStatus != "free" {
		t.Fatalf("expected actor 2 to be free, got %s", report.Workloads[1].LoadStatus)
	}

	balanced := AutoBalance(cues, chars, actors, ConflictMinGapMs, false)
	conflicts := DetectConflicts(cues, balanced, actors, ConflictMinGapMs)
	if len(conflicts) != 0 {
		t.Fatalf("expected AutoBalance to avoid conflicts by placing Villain on a2, got %+v (chars=%+v)", conflicts, balanced)
	}
	if balanced[1].ActorID != "a2" {
		t.Fatalf("expected Villain assigned to a2, got %s", balanced[1].ActorID)
	}
}
