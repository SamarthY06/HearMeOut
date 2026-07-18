package session

import (
	"testing"

	"github.com/google/uuid"
)

// fixed ids so assertions are readable.
var (
	idA = uuid.MustParse("00000000-0000-0000-0000-0000000000a1")
	idB = uuid.MustParse("00000000-0000-0000-0000-0000000000b2")
	idC = uuid.MustParse("00000000-0000-0000-0000-0000000000c3")
)

func cand(id uuid.UUID, p Prefs) Candidate { return Candidate{ID: id, Prefs: p} }

func indexOf(ids []uuid.UUID, want uuid.UUID) int {
	for i, id := range ids {
		if id == want {
			return i
		}
	}
	return -1
}

func TestRank_TopicFitWins(t *testing.T) {
	cands := []Candidate{
		cand(idA, Prefs{Langs: []string{"en"}, Topics: []string{"work"}}),    // lang only
		cand(idB, Prefs{Langs: []string{"en"}, Topics: []string{"anxiety"}}), // lang + topic
	}
	got := Rank(MatchRequest{Langs: []string{"en"}, Topics: []string{"anxiety"}}, cands, 100, 1)
	if len(got) != 2 || got[0] != idB {
		t.Fatalf("ranked = %v, want topic-matching %s first", got, idB)
	}
}

func TestRank_GenderHardFilter(t *testing.T) {
	cands := []Candidate{
		cand(idA, Prefs{Gender: "male", Topics: []string{"stress"}}),
		cand(idB, Prefs{Gender: "female", Topics: []string{"stress"}}),
	}
	got := Rank(MatchRequest{Topics: []string{"stress"}, GenderPref: "female"}, cands, 100, 1)
	if len(got) != 1 || got[0] != idB {
		t.Fatalf("ranked = %v, want only the female listener %s", got, idB)
	}
}

func TestRank_GenderAnyIsUnbiased(t *testing.T) {
	cands := []Candidate{
		cand(idA, Prefs{Gender: "male"}),
		cand(idB, Prefs{Gender: "female"}),
	}
	for _, pref := range []string{"", "any"} {
		got := Rank(MatchRequest{GenderPref: pref}, cands, 100, 1)
		if len(got) != 2 {
			t.Errorf("gender %q kept %d, want both", pref, len(got))
		}
	}
}

func TestRank_LanguageNoOverlapExcluded(t *testing.T) {
	cands := []Candidate{
		cand(idA, Prefs{Langs: []string{"ta"}, Topics: []string{"stress"}}), // no shared lang
		cand(idB, Prefs{Langs: []string{"en"}, Topics: []string{"stress"}}), // shares en
	}
	got := Rank(MatchRequest{Langs: []string{"en"}, Topics: []string{"stress"}}, cands, 100, 1)
	if len(got) != 1 || got[0] != idB {
		t.Fatalf("ranked = %v, want only the english-speaking %s", got, idB)
	}
}

func TestRank_ExcludesSelf(t *testing.T) {
	cands := []Candidate{cand(idA, Prefs{}), cand(idB, Prefs{})}
	got := Rank(MatchRequest{Exclude: idA}, cands, 100, 1)
	if indexOf(got, idA) != -1 {
		t.Fatalf("ranked = %v, must not contain self %s", got, idA)
	}
}

func TestRank_FairnessFavoursLongestIdle(t *testing.T) {
	// Identical on every soft signal except idle time; the one who has waited
	// longest (smaller AvailAt) should rank first.
	cands := []Candidate{
		cand(idA, Prefs{Topics: []string{"stress"}, AvailAt: 1000}), // just arrived
		cand(idB, Prefs{Topics: []string{"stress"}, AvailAt: 100}),  // waiting longer
	}
	got := Rank(MatchRequest{Topics: []string{"stress"}}, cands, 1000, 7)
	if len(got) != 2 || got[0] != idB {
		t.Fatalf("ranked = %v, want longest-waiting %s first", got, idB)
	}
}

func TestRank_DeterministicForSameSeed(t *testing.T) {
	cands := []Candidate{cand(idA, Prefs{}), cand(idB, Prefs{}), cand(idC, Prefs{})}
	req := MatchRequest{} // all equal -> order decided purely by the seeded shuffle
	first := Rank(req, cands, 100, 12345)
	for i := 0; i < 5; i++ {
		again := Rank(req, cands, 100, 12345)
		if len(first) != len(again) {
			t.Fatalf("length changed: %d vs %d", len(first), len(again))
		}
		for j := range first {
			if first[j] != again[j] {
				t.Fatalf("same seed gave different order: %v vs %v", first, again)
			}
		}
	}
}

func TestRank_EmptyPool(t *testing.T) {
	if got := Rank(MatchRequest{}, nil, 100, 1); len(got) != 0 {
		t.Fatalf("ranked = %v, want empty", got)
	}
}

func TestPassesHardFilters_ConcreteGenderExcludesUnknown(t *testing.T) {
	unknown := cand(idA, Prefs{Gender: ""}) // profiles.gender is nullable -> ""
	female := cand(idB, Prefs{Gender: "female"})
	req := MatchRequest{GenderPref: "female"}
	if passesHardFilters(req, unknown) {
		t.Error("a concrete gender filter must exclude unknown-gender listeners")
	}
	if !passesHardFilters(req, female) {
		t.Error("a matching-gender listener must pass")
	}
	// "any"/"" preference keeps everyone (no gender filter).
	for _, pref := range []string{"", "any"} {
		if !passesHardFilters(MatchRequest{GenderPref: pref}, unknown) {
			t.Errorf("pref %q must not filter on gender", pref)
		}
	}
}

func TestSelectOrder_HardFilterAndDeterminism(t *testing.T) {
	// idA fails the gender filter; only idB and idC survive.
	cands := []Candidate{
		cand(idA, Prefs{Gender: "male", Topics: []string{"stress"}}),
		cand(idB, Prefs{Gender: "female", Topics: []string{"stress"}}),
		cand(idC, Prefs{Gender: "female", Topics: []string{"stress"}}),
	}
	req := MatchRequest{Topics: []string{"stress"}, GenderPref: "female"}
	got := SelectOrder(req, cands, nil, 100, 0.15, 999)
	if len(got) != 2 {
		t.Fatalf("selected %d, want 2 (idA filtered by gender)", len(got))
	}
	if indexOf(got, idA) != -1 {
		t.Errorf("selection %v must not contain the filtered-out %s", got, idA)
	}
	// Same seed -> same order (reproducible sampling).
	again := SelectOrder(req, cands, nil, 100, 0.15, 999)
	for i := range got {
		if got[i] != again[i] {
			t.Fatalf("same seed gave different order: %v vs %v", got, again)
		}
	}
}

func TestSelectOrder_LoadBalances(t *testing.T) {
	// Two identical top candidates; one is already ringing (load 1). Over many
	// seeds the idle one should be sampled first more often (weight halved for the
	// loaded one), proving the 1/(1+load) load term biases away from a busy listener.
	cands := []Candidate{
		cand(idA, Prefs{Topics: []string{"stress"}, Rating: 5, Sessions: 10}),
		cand(idB, Prefs{Topics: []string{"stress"}, Rating: 5, Sessions: 10}),
	}
	req := MatchRequest{Topics: []string{"stress"}}
	load := map[uuid.UUID]int{idA: 1} // idA busy
	idleFirst := 0
	for seed := int64(0); seed < 200; seed++ {
		got := SelectOrder(req, cands, load, 100, 0.15, seed)
		if len(got) == 2 && got[0] == idB {
			idleFirst++
		}
	}
	if idleFirst <= 100 {
		t.Errorf("idle listener ranked first %d/200, want a clear majority (load balancing)", idleFirst)
	}
}
