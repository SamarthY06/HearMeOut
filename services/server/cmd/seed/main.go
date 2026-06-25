// Command seed populates the database with verified dummy listener profiles and
// marks them available in Redis, so the "Browse listeners" directory and
// matching can be exercised end-to-end. It is idempotent: each seed listener
// has a deterministic identity, so re-running updates rather than duplicates.
//
// Usage:
//
//	seed          # create/update seed listeners and mark them available
//	seed -clear   # remove all seed listeners (accounts + redis presence)
//
// These are clearly-marked test accounts and should be removed before launch
// with `seed -clear`.
package main

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"time"

	"github.com/google/uuid"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/cache"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/config"
	"github.com/hearmeout/hearmeout/services/server/internal/platform/db"
	"github.com/hearmeout/hearmeout/services/server/internal/session"
)

// seedTag is embedded in each seed account's phone_hash input so we can find
// and remove them later, and so identities are stable across runs.
const seedTag = "hmo-seed-listener"

type seedPrompt struct {
	Q string `json:"q"`
	A string `json:"a"`
}

type seedListener struct {
	Alias     string
	Gender    string
	Languages []string
	Topics    []string
	Bio       string
	About     string
	Prompts   []seedPrompt
}

var seedListeners = []seedListener{
	{"Rahul", "male", []string{"Hindi", "English"}, []string{"Stress", "Work"}, "Software engineer by day. I know burnout - happy to just listen.",
		"Grew up in a small town, moved to the city for work. I value honest, unhurried conversations.",
		seedPromptList("A good day for me is", "a long walk and no notifications", "Talk to me about", "anything that's been sitting on your chest")},
	{"Meera", "female", []string{"Hindi", "Marathi"}, []string{"Anxiety", "Family"}, "Calm presence. We can take it slow, one breath at a time.",
		"I practice mindfulness and love the quiet of early mornings. No topic is too small.",
		seedPromptList("Something that calms me", "chai and rain on the window", "I'm here when", "you just need to be heard")},
	{"Aisha", "female", []string{"English", "Hindi"}, []string{"Relationships", "Loneliness"}, "No judgment here. Tell me what's weighing on you.",
		"Big believer in second chances and slow Sundays. I listen first, advise only if you want it.",
		seedPromptList("My comfort show", "anything cozy and low-stakes", "Ask me about", "navigating tricky relationships")},
	{"Kabir", "male", []string{"Punjabi", "Hindi"}, []string{"Studies", "Stress"}, "Been through exam pressure too. Let's talk it out.",
		"Survived years of competitive exams. I get the pressure, and I'm here without judgment.",
		seedPromptList("How I unwind", "loud music and a long drive", "I can help with", "study stress and burnout")},
	{"Tara", "female", []string{"English", "Bengali"}, []string{"Grief", "Loneliness"}, "Loss is heavy. I'm here to sit with you through it.",
		"I've walked through grief myself. There's no timeline, and you don't have to do it alone.",
		seedPromptList("A small thing that helps", "writing a letter you never send", "Sit with me about", "the people we miss")},
	{"Dev", "male", []string{"English", "Telugu"}, []string{"Work", "Anxiety"}, "Quiet listener. Sometimes saying it out loud helps.",
		"Introvert who finds words for feelings. I won't rush you or fill the silence for you.",
		seedPromptList("My happy place", "a bookstore on a rainy day", "Tell me about", "the thing you keep overthinking")},
	{"Noor", "nonbinary", []string{"English", "Hindi"}, []string{"Relationships", "Family"}, "Safe space, always. Share at your own pace.",
		"I care about people feeling seen exactly as they are. Pronouns they/them.",
		seedPromptList("What grounds me", "cooking for friends", "You can talk to me about", "identity, family, belonging")},
	{"Sana", "female", []string{"Hindi", "Tamil"}, []string{"Loneliness", "Stress"}, "A warm cup of chai and an open ear. That's me.",
		"Warm, patient, and a little goofy. I think laughter and listening can live in the same room.",
		seedPromptList("My go-to comfort", "old film songs", "Come to me when", "the day got too loud")},
}

// seedPromptList builds a []seedPrompt from alternating q,a strings.
func seedPromptList(qa ...string) []seedPrompt {
	out := []seedPrompt{}
	for i := 0; i+1 < len(qa); i += 2 {
		out = append(out, seedPrompt{Q: qa[i], A: qa[i+1]})
	}
	return out
}

func seedID(i int) []byte {
	sum := sha256.Sum256([]byte(fmt.Sprintf("%s-%d", seedTag, i)))
	return sum[:]
}

func main() {
	clear := flag.Bool("clear", false, "remove all seed listeners")
	flag.Parse()

	cfg, err := config.Load()
	if err != nil {
		fail("config", err)
	}
	ctx := context.Background()

	pool, err := db.New(ctx, cfg.DatabaseURL)
	if err != nil {
		fail("postgres", err)
	}
	defer pool.Close()

	rdb, err := cache.New(ctx, cfg.RedisAddr)
	if err != nil {
		fail("redis", err)
	}
	defer rdb.Close()

	matcher := session.NewMatcher(rdb.Client)

	if *clear {
		clearSeeds(ctx, pool, matcher)
		return
	}

	created, updated := 0, 0
	for i, s := range seedListeners {
		hash := seedID(i)

		var id uuid.UUID
		err := pool.Pool.QueryRow(ctx,
			`INSERT INTO accounts (phone_hash, role, verification_status) VALUES ($1,'seeker','verified')
			 ON CONFLICT (phone_hash) DO NOTHING RETURNING id`, hash).Scan(&id)
		if err != nil {
			// Already exists - look it up.
			if e := pool.Pool.QueryRow(ctx,
				`SELECT id FROM accounts WHERE phone_hash=$1`, hash).Scan(&id); e != nil {
				fail("lookup account", e)
			}
			updated++
		} else {
			created++
		}

		// Account-level identity verification gates discovery now; keep seeds
		// verified so the browse directory is populated.
		if _, err := pool.Pool.Exec(ctx,
			`UPDATE accounts SET verification_status='verified', updated_at=now() WHERE id=$1`, id); err != nil {
			fail("verify account", err)
		}

		prompts, _ := json.Marshal(s.Prompts)
		if _, err := pool.Pool.Exec(ctx,
			`INSERT INTO profiles (account_id, alias, gender, languages, topics, about, prompts, onboarded)
			 VALUES ($1,$2,$3::gender_type,$4,$5,$6,$7::jsonb,true)
			 ON CONFLICT (account_id) DO UPDATE
			   SET alias=EXCLUDED.alias, gender=EXCLUDED.gender,
			       languages=EXCLUDED.languages, topics=EXCLUDED.topics,
			       about=EXCLUDED.about, prompts=EXCLUDED.prompts, onboarded=true`,
			id, s.Alias, s.Gender, s.Languages, s.Topics, s.About, string(prompts)); err != nil {
			fail("upsert profile", err)
		}

		if _, err := pool.Pool.Exec(ctx,
			`INSERT INTO listeners (account_id, bio, verification_status)
			 VALUES ($1,$2,'verified')
			 ON CONFLICT (account_id) DO UPDATE
			   SET bio=EXCLUDED.bio, verification_status='verified', updated_at=now()`,
			id, s.Bio); err != nil {
			fail("upsert listener", err)
		}

		if err := matcher.SetAvailable(ctx, id, session.Prefs{
			Langs:  s.Languages,
			Topics: s.Topics,
			Gender: s.Gender,
		}, time.Now().Unix()); err != nil {
			fail("set available", err)
		}
		fmt.Printf("  seeded listener %-7s (%s) -> %s [available]\n", s.Alias, s.Gender, id)
	}

	fmt.Printf("done: %d created, %d updated, %d available in pool\n", created, updated, len(seedListeners))
}

func clearSeeds(ctx context.Context, pool *db.Pool, matcher *session.Matcher) {
	removed := 0
	for i := range seedListeners {
		hash := seedID(i)
		var id uuid.UUID
		err := pool.Pool.QueryRow(ctx, `SELECT id FROM accounts WHERE phone_hash=$1`, hash).Scan(&id)
		if err != nil {
			continue // not present
		}
		_ = matcher.SetUnavailable(ctx, id)
		if _, err := pool.Pool.Exec(ctx, `DELETE FROM accounts WHERE id=$1`, id); err != nil {
			fail("delete account", err)
		}
		removed++
	}
	fmt.Printf("cleared %d seed listeners\n", removed)
}

func fail(stage string, err error) {
	fmt.Fprintf(os.Stderr, "seed: %s: %v\n", stage, err)
	os.Exit(1)
}
