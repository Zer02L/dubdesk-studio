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

func TestGenderInferenceAndSmartAutoBalance(t *testing.T) {
	actors := []Actor{
		{ID: "a-m", Name: "Алексей", VoiceType: "Баритон"},
		{ID: "a-f", Name: "Мария", VoiceType: "Сопрано"},
	}
	if got := InferActorGender(actors[0]); got != "male" {
		t.Fatalf("InferActorGender male = %s", got)
	}
	if got := InferActorGender(actors[1]); got != "female" {
		t.Fatalf("InferActorGender female = %s", got)
	}

	chars := []Character{
		{ID: "c1", Name: "Spike Spiegel"},
		{ID: "c2", Name: "Faye Valentine"},
		{ID: "c3", Name: "Неизвестный голос"},
		{ID: "c4", Name: "Аноним", Note: "Озвучивает девушка"},
	}
	cues := []Cue{
		{ID: "q1", CharacterID: "c1", StartMs: 1000, EndMs: 4000, Text: "Я пошёл вперёд."},
		{ID: "q2", CharacterID: "c2", StartMs: 5000, EndMs: 8000, Text: "Привет!"},
		{ID: "q3", CharacterID: "c3", StartMs: 9000, EndMs: 12000, Text: "Я была уверена в этом!"},
		{ID: "q4", CharacterID: "c4", StartMs: 13000, EndMs: 16000, Text: "Привет."},
	}

	classified := AutoClassifyCharactersGender(chars, cues, false)
	if classified.MaleCount != 1 || classified.FemaleCount != 3 || classified.NeutralCount != 0 {
		t.Fatalf("unexpected gender classify counts: %+v", classified)
	}

	balanced := AutoBalance(cues, chars, actors, ConflictMinGapMs, true)
	if balanced[0].ActorID != "a-m" {
		t.Fatalf("expected Spike assigned to male actor a-m, got %s", balanced[0].ActorID)
	}
	if balanced[1].ActorID != "a-f" {
		t.Fatalf("expected Faye assigned to female actor a-f, got %s", balanced[1].ActorID)
	}
	if balanced[2].ActorID != "a-f" || balanced[3].ActorID != "a-f" {
		t.Fatalf("expected female roles assigned to a-f, got c3=%s c4=%s", balanced[2].ActorID, balanced[3].ActorID)
	}
}

func TestAutoBalanceOnlyCurrentEpisode(t *testing.T) {
	actors := []Actor{{ID: "a1", Name: "Actor 1"}, {ID: "a2", Name: "Actor 2"}}
	chars := []Character{
		{ID: "hero", Name: "Hero"},
		{ID: "villain", Name: "Villain"},
		{ID: "off", Name: "Whole-title only", ActorID: "a2"},
	}
	cues := []Cue{
		{ID: "1", CharacterID: "hero", StartMs: 1000, EndMs: 5000, Status: "pending"},
		{ID: "2", CharacterID: "villain", StartMs: 20000, EndMs: 24000, Status: "pending"},
	}

	balanced := AutoBalance(cues, chars, actors, ConflictMinGapMs, true)
	byID := make(map[string]Character, len(balanced))
	for _, ch := range balanced {
		byID[ch.ID] = ch
	}
	if byID["hero"].ActorID == "" || byID["villain"].ActorID == "" {
		t.Fatalf("expected both speaking characters assigned, got %+v", byID)
	}
	if byID["off"].ActorID != "a2" {
		t.Fatalf("character without lines in this episode must keep its assignment, got %+v", byID["off"])
	}

	report := ComputeWorkloads(cues, chars, actors)
	for _, w := range report.Workloads {
		if w.Actor.ID == "a2" && w.CharacterCount != 0 {
			t.Fatalf("workload must exclude characters without episode cues: %+v", w)
		}
	}
}

func TestInferCharacterGenderAccuracy(t *testing.T) {
	tests := []struct {
		name string
		char Character
		cues []Cue
		want string
	}{
		// Unisex names resolved by surname or cues
		{name: "unisex sasha fem surname", char: Character{Name: "Саша Иванова"}, want: "female"},
		{name: "unisex sasha male surname", char: Character{Name: "Саша Иванов"}, want: "male"},
		{name: "unisex sasha fem cue with adverb", char: Character{ID: "c1", Name: "Саша"}, cues: []Cue{{CharacterID: "c1", Text: "Я уже пошла домой."}}, want: "female"},
		{name: "unisex zhenya male cue with adverbs", char: Character{ID: "c2", Name: "Женя"}, cues: []Cue{{CharacterID: "c2", Text: "Я так и не понял, зачем это."}}, want: "male"},

		// Profession titles must not override explicit female names
		{name: "doctor with female name", char: Character{Name: "Доктор Анна"}, want: "female"},
		{name: "captain with female name", char: Character{Name: "Капитан Фэй"}, want: "female"},
		{name: "doctor with female jp ending", char: Character{Name: "Доктор Акико"}, want: "female"},
		{name: "guard without female signal", char: Character{Name: "Охранник 1"}, want: "male"},
		{name: "soldier without female signal", char: Character{Name: "Солдат 2"}, want: "male"},

		// Japanese honorifics & surname-first order
		{name: "onii-chan ru", char: Character{Name: "Онии-тян"}, want: "male"},
		{name: "onii-chan en", char: Character{Name: "Onii-chan"}, want: "male"},
		{name: "onee-chan en", char: Character{Name: "Onee-chan"}, want: "female"},
		{name: "akihiko male -hiko", char: Character{Name: "Акихико"}, want: "male"},
		{name: "akihiko en male -hiko", char: Character{Name: "Akihiko"}, want: "male"},
		{name: "tanaka kenji surname-first male", char: Character{Name: "Танака Кэндзи"}, want: "male"},
		{name: "tanaka hanako surname-first female", char: Character{Name: "Танака Ханако"}, want: "female"},
		{name: "kurosawa riko surname-first female", char: Character{Name: "Куросава Рико"}, want: "female"},

		// Russian surnames, patronymics & -ина names
		{name: "ru female surname -ova", char: Character{Name: "Соколова"}, want: "female"},
		{name: "ru female surname -skaya", char: Character{Name: "Покровская"}, want: "female"},
		{name: "ru female name -ina", char: Character{Name: "Алина"}, want: "female"},
		{name: "ru female patronymic", char: Character{Name: "Петровна"}, want: "female"},
		{name: "ru male surname -ov", char: Character{Name: "Соколов"}, want: "male"},
		{name: "ru male patronymic", char: Character{Name: "Петрович"}, want: "male"},

		// Western names & Latin endings
		{name: "western male john", char: Character{Name: "John"}, want: "male"},
		{name: "western female sarah", char: Character{Name: "Sarah"}, want: "female"},
		{name: "latin male -ius", char: Character{Name: "Aurelius"}, want: "male"},
		{name: "latin female -ette", char: Character{Name: "Cosette"}, want: "female"},

		// Neutral prefixes vs gendered voice/narrator
		{name: "neutral announcer", char: Character{Name: "Диктор эфира"}, want: "neutral"},
		{name: "female voice prefix", char: Character{Name: "Голос девушки"}, want: "female"},
		{name: "female narrator", char: Character{Name: "Рассказчица"}, want: "female"},

		// Note & English 1st-person cues
		{name: "note female word boundary", char: Character{Name: "Агент", Note: "Female lead"}, want: "female"},
		{name: "note male pronoun", char: Character{Name: "Агент", Note: "Bounty hunter (he)"}, want: "male"},
		{name: "en 1st person female", char: Character{ID: "c3", Name: "Stranger"}, cues: []Cue{{CharacterID: "c3", Text: "I'm a princess, not a prisoner!"}}, want: "female"},
		{name: "en 1st person male", char: Character{ID: "c4", Name: "Stranger"}, cues: []Cue{{CharacterID: "c4", Text: "I am your brother."}}, want: "male"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := InferCharacterGender(tc.char, tc.cues)
			if got != tc.want {
				t.Fatalf("InferCharacterGender(%+v) = %q, want %q", tc.char, got, tc.want)
			}
		})
	}

	// Neutral characters must be re-evaluated from cues even when forceRedetect is false,
	// while explicit male/female assignments are preserved.
	batch := []Character{
		{ID: "n1", Name: "Саша", Gender: "neutral"},
		{ID: "m1", Name: "Аноним", Gender: "male"},
	}
	batchCues := []Cue{
		{CharacterID: "n1", Text: "Я сама во всём разобралась."},
		{CharacterID: "m1", Text: "Я сама во всём разобралась."},
	}
	res := AutoClassifyCharactersGender(batch, batchCues, false)
	if res.Characters[0].Gender != "female" {
		t.Fatalf("expected neutral character to be re-detected as female from cues, got %s", res.Characters[0].Gender)
	}
	if res.Characters[1].Gender != "male" {
		t.Fatalf("expected explicit male character to stay male when forceRedetect=false, got %s", res.Characters[1].Gender)
	}
}

func TestSmartAutoBalanceAvoidsConflictTrapAndSpreadsLeads(t *testing.T) {
	actors := []Actor{
		{ID: "a1", Name: "Актёр 1", Gender: "male", VoiceType: "Тенор · универсальный"},
		{ID: "a2", Name: "Актёр 2", Gender: "male", VoiceType: "Баритон"},
	}
	// Gabimaru (long, 20s) + SoloMonolog (15s, no conflicts with anyone) + Hoko (8s, rapid dialogue with Gabimaru).
	// A naive duration-only greedy places Gabimaru -> a1, SoloMonolog -> a2 (lower load), then Hoko has to conflict with Gabimaru on a1 or SoloMonolog?
	// Make Hoko ALSO conflict with SoloMonolog if placed on a2? No, even simpler:
	// Suppose a1 is Gabimaru (20s) and SoloMonolog (15s) does NOT conflict with Gabimaru,
	// while Hoko (10s) conflicts heavily with Gabimaru AND slightly with SoloMonolog:
	// putting Gabimaru + SoloMonolog on a1 and Hoko on a2 yields 0 conflicts!
	chars := []Character{
		{ID: "gabi", Name: "Габимару", Gender: "male", Role: "MAIN"},
		{ID: "solo", Name: "Страж", Gender: "male", Role: "SUPPORTING"},
		{ID: "hoko", Name: "Хоко", Gender: "male", Role: "MAIN"},
	}
	cues := []Cue{
		{ID: "1", CharacterID: "gabi", StartMs: 1000, EndMs: 21000},
		{ID: "2", CharacterID: "hoko", StartMs: 21200, EndMs: 25200},
		{ID: "3", CharacterID: "gabi", StartMs: 25400, EndMs: 30400},
		{ID: "4", CharacterID: "hoko", StartMs: 30600, EndMs: 34600},
		{ID: "5", CharacterID: "solo", StartMs: 45000, EndMs: 60000},
	}

	balanced := AutoBalance(cues, chars, actors, ConflictMinGapMs, true)
	conflicts := DetectConflicts(cues, balanced, actors, ConflictMinGapMs)
	if len(conflicts) != 0 {
		t.Fatalf("expected 0 conflicts after smart AutoBalance, got %+v (chars=%+v)", conflicts, balanced)
	}
	byID := make(map[string]Character, len(balanced))
	for _, c := range balanced {
		byID[c.ID] = c
	}
	if byID["gabi"].ActorID == byID["hoko"].ActorID {
		t.Fatalf("expected MAIN leads Gabimaru and Hoko on different actors, both got %s", byID["gabi"].ActorID)
	}
}

func TestSmartAutoBalanceVoiceAffinity(t *testing.T) {
	actors := []Actor{
		{ID: "a-kid", Name: "Дима", Gender: "male", VoiceType: "Детский / Юный"},
		{ID: "a-bass", Name: "Иван", Gender: "male", VoiceType: "Бас"},
	}
	chars := []Character{
		{ID: "c-kid", Name: "Мальчик", Gender: "male"},
		{ID: "c-elder", Name: "Старик командир", Gender: "male"},
	}
	cues := []Cue{
		{ID: "1", CharacterID: "c-kid", StartMs: 1000, EndMs: 4000},
		{ID: "2", CharacterID: "c-elder", StartMs: 10000, EndMs: 13000},
	}

	balanced := AutoBalance(cues, chars, actors, ConflictMinGapMs, true)
	byID := make(map[string]Character, len(balanced))
	for _, c := range balanced {
		byID[c.ID] = c
	}
	if byID["c-kid"].ActorID != "a-kid" {
		t.Fatalf("expected child character on young-voice actor, got %s", byID["c-kid"].ActorID)
	}
	if byID["c-elder"].ActorID != "a-bass" {
		t.Fatalf("expected elder commander on bass actor, got %s", byID["c-elder"].ActorID)
	}
}

func TestAutoBalanceAndWorkloadWithoutLinkedCues(t *testing.T) {
	actors := []Actor{
		{ID: "a1", Name: "Иван", Gender: "male"},
		{ID: "a2", Name: "Пётр", Gender: "male"},
		{ID: "a3", Name: "Анна", Gender: "female"},
	}
	chars := []Character{
		{ID: "c1", Name: "Дэндзи", Role: "Main", Gender: "male", ActorID: "a1"},
		{ID: "c2", Name: "Бим", Role: "Supporting", Gender: "male"},
		{ID: "c3", Name: "Номо", Role: "Supporting", Gender: "male"},
		{ID: "c4", Name: "Резе", Role: "Main", Gender: "female"},
		{ID: "c5", Name: "Макима", Role: "Supporting", Gender: "female"},
	}
	cues := []Cue{
		{ID: "q1", CharacterID: "", StartMs: 1000, EndMs: 2500},
		{ID: "q2", CharacterID: "", StartMs: 3000, EndMs: 4500},
	}

	balanced := AutoBalance(cues, chars, actors, ConflictMinGapMs, false)
	byID := make(map[string]Character, len(balanced))
	for _, ch := range balanced {
		byID[ch.ID] = ch
		if ch.ActorID == "" {
			t.Fatalf("expected character %s to be assigned when no cues are linked", ch.ID)
		}
	}
	if byID["c1"].ActorID != "a1" {
		t.Fatalf("expected existing assignment on c1 to be preserved when reassignAll=false, got %s", byID["c1"].ActorID)
	}
	if byID["c4"].ActorID != "a3" || byID["c5"].ActorID != "a3" {
		t.Fatalf("expected female characters on female actor a3, got c4=%s c5=%s", byID["c4"].ActorID, byID["c5"].ActorID)
	}
	if byID["c2"].ActorID == "a1" && byID["c3"].ActorID == "a1" {
		t.Fatalf("expected male characters to be balanced across a1 and a2, got c2=%s c3=%s", byID["c2"].ActorID, byID["c3"].ActorID)
	}

	report := ComputeWorkloads(cues, balanced, actors)
	totalAssigned := 0
	for _, w := range report.Workloads {
		totalAssigned += w.CharacterCount
	}
	if totalAssigned != len(chars) {
		t.Fatalf("expected all %d assigned characters in workload fallback, got %d", len(chars), totalAssigned)
	}
}

func TestSelectVoiceSampleCandidates(t *testing.T) {
	t.Run("solo medium dialogue beats overlapping and short interjection cues", func(t *testing.T) {
		cues := []Cue{
			{ID: "short", CharacterID: "c1", StartMs: 1000, EndMs: 1600, Text: "А?!"},
			{ID: "overlap", CharacterID: "c1", StartMs: 5000, EndMs: 8500, Text: "Это перекрытая длинная реплика персонажа"},
			{ID: "other_ov", CharacterID: "c2", StartMs: 5500, EndMs: 8000, Text: "Другой голос сверху"},
			{ID: "clean", CharacterID: "c1", StartMs: 20000, EndMs: 23800, Text: "Я готов выдвигаться прямо сейчас, прикрой меня!"},
			{ID: "music", CharacterID: "c1", StartMs: 40000, EndMs: 43500, Text: "♪ Напевает мелодию ♪"},
		}
		got := SelectVoiceSampleCandidates(cues, "c1", 3)
		if len(got) != 3 {
			t.Fatalf("expected 3 candidates, got %d: %+v", len(got), got)
		}
		if got[0].CueID != "clean" || got[0].OverlapMs != 0 {
			t.Fatalf("expected clean solo dialogue first, got %+v", got[0])
		}
		if got[0].ClipStartMs != 19850 || got[0].ClipDurMs != 4150 {
			t.Fatalf("expected padded window [19850, +4150], got start=%d dur=%d", got[0].ClipStartMs, got[0].ClipDurMs)
		}
	})

	t.Run("neighbor-clamped padding does not cross adjacent speakers", func(t *testing.T) {
		cues := []Cue{
			{ID: "prev", CharacterID: "c2", StartMs: 1000, EndMs: 2950, Text: "Предыдущая реплика"},
			{ID: "target", CharacterID: "c1", StartMs: 3000, EndMs: 6000, Text: "Привет, проверь соседние границы паузы!"},
			{ID: "next", CharacterID: "c2", StartMs: 6050, EndMs: 8000, Text: "Следующая реплика"},
		}
		got := SelectVoiceSampleCandidates(cues, "c1", 3)
		if len(got) != 1 {
			t.Fatalf("expected 1 candidate, got %d", len(got))
		}
		if got[0].ClipStartMs != 2950 {
			t.Fatalf("expected ClipStartMs clamped to 2950, got %d", got[0].ClipStartMs)
		}
		if got[0].ClipStartMs+got[0].ClipDurMs != 6050 {
			t.Fatalf("expected ClipEnd clamped to 6050, got %d", got[0].ClipStartMs+got[0].ClipDurMs)
		}
	})

	t.Run("caps long clips at 7000ms", func(t *testing.T) {
		cues := []Cue{
			{ID: "long", CharacterID: "c1", StartMs: 10000, EndMs: 22000, Text: "Очень длинный монолог на двенадцать секунд без перерыва."},
		}
		got := SelectVoiceSampleCandidates(cues, "c1", 3)
		if len(got) != 1 || got[0].ClipDurMs != 7000 {
			t.Fatalf("expected ClipDurMs capped at 7000ms, got %+v", got)
		}
	})

	t.Run("temporal spread across 3 candidates", func(t *testing.T) {
		cues := []Cue{
			{ID: "a1", CharacterID: "c1", StartMs: 1000, EndMs: 4800, Text: "Первая чистая фраза из начала серии."},
			{ID: "a2", CharacterID: "c1", StartMs: 5200, EndMs: 9000, Text: "Вторая чистая фраза совсем рядом с первой."},
			{ID: "b1", CharacterID: "c1", StartMs: 30000, EndMs: 33800, Text: "Чистая фраза из середины серии для примера."},
			{ID: "c1", CharacterID: "c1", StartMs: 65000, EndMs: 68800, Text: "Чистая фраза из концовки этой серии."},
		}
		got := SelectVoiceSampleCandidates(cues, "c1", 3)
		if len(got) != 3 {
			t.Fatalf("expected 3 candidates, got %d", len(got))
		}
		ids := map[string]bool{got[0].CueID: true, got[1].CueID: true, got[2].CueID: true}
		if !ids["a1"] || !ids["b1"] || !ids["c1"] {
			t.Fatalf("expected temporally spread picks a1/b1/c1, got %+v", got)
		}
	})

	t.Run("fallback for single short or overlapping cue and empty inputs", func(t *testing.T) {
		if got := SelectVoiceSampleCandidates(nil, "c1", 3); got != nil {
			t.Fatalf("expected nil for empty cues, got %+v", got)
		}
		if got := SelectVoiceSampleCandidates([]Cue{{ID: "x", CharacterID: "c1", StartMs: 100, EndMs: 300}}, "", 3); got != nil {
			t.Fatalf("expected nil for empty charID, got %+v", got)
		}
		cues := []Cue{
			{ID: "tiny", CharacterID: "c1", StartMs: 2000, EndMs: 2200, Text: "Эй!"},
			{ID: "ov", CharacterID: "c2", StartMs: 1900, EndMs: 2400, Text: "Фон"},
		}
		got := SelectVoiceSampleCandidates(cues, "c1", 0)
		if len(got) != 1 || got[0].CueID != "tiny" || got[0].OverlapMs != 200 {
			t.Fatalf("expected fallback single short overlapping cue, got %+v", got)
		}
		if got[0].ClipDurMs < 200 || got[0].ClipDurMs > 800 {
			t.Fatalf("unexpected fallback ClipDurMs: %d", got[0].ClipDurMs)
		}
	})
}
