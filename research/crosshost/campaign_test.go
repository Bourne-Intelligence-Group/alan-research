package crosshost

import (
	"context"
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"strconv"
	"sync"
	"testing"
)

// The campaign runs seeded random fault schedules for each settlement policy
// and counts outcomes. The fault plan is a function of the seed and the order
// of connections, which is deterministic because A runs one send at a time;
// timing (A's 300 ms timeout against a held request) is not.
//
// CROSSHOST_TRIALS sets the trials per policy (default 4). CROSSHOST_OUT, when
// set, names a file the per-policy totals are written to as JSON.

var campaignTexts = []string{"alpha", "beta"}

type tally struct {
	Policy      Policy `json:"policy"`
	Trials      int    `json:"trials"`
	ExactlyOnce int    `json:"delivered_exactly_once"` // A succeeded and B accepted each text once
	Failed      int    `json:"failed_honestly"`        // A failed, no text accepted twice
	Stuck       int    `json:"stuck"`                  // A's run still open after the fault-free tail
	StuckOnAdm  int    `json:"stuck_on_admitted"`      // stuck, and every unknown send is admitted at B
	Duplicates  int    `json:"duplicate"`              // some text accepted more than once
	Contradict  int    `json:"contradicted"`           // a not-applied claim whose key B admitted
	Invented    int    `json:"invented"`               // A recorded admitted, B holds no admission
	Sends       int    `json:"sends"`
	Unknown     int    `json:"unknown_after_round"` // unknown sends seen by the driver
	Faults      map[string]int
}

func plan(rng *rand.Rand, mu *sync.Mutex, live *bool) func(op, key string) Fault {
	return func(op, key string) Fault {
		mu.Lock()
		defer mu.Unlock()
		if !*live {
			return Pass
		}
		x := rng.Float64()
		if op == "send" {
			switch {
			case x < 0.45:
				return Pass
			case x < 0.60:
				return DropRequest
			case x < 0.75:
				return DropReply
			default:
				return Hold
			}
		}
		switch {
		case x < 0.70:
			return Pass
		case x < 0.80:
			return DropRequest
		case x < 0.90:
			return DropReply
		default:
			return Hold
		}
	}
}

func trial(t *testing.T, p Policy, seed int64, tot *tally) {
	r := newRig(t, rigOptions{texts: campaignTexts, attempts: 3})
	rng := rand.New(rand.NewSource(seed))
	var mu sync.Mutex
	live := true
	r.proxy.Plan = plan(rand.New(rand.NewSource(seed*7919)), &mu, &live)
	ctx := context.Background()
	var claims []Claim
	const rounds = 4
	for i := 0; i < rounds; i++ {
		r.runA()
		c := r.settle(p)
		claims = append(claims, c...)
		tot.Unknown += len(c)
		if rng.Intn(2) == 0 {
			r.proxy.Heal(ctx)
		}
	}
	// Fault-free tail: the partition heals and stays healed.
	mu.Lock()
	live = false
	mu.Unlock()
	r.proxy.Heal(ctx)
	for i := 0; i < 2; i++ {
		r.runA()
		claims = append(claims, r.settle(p)...)
	}
	r.runA()
	for _, e := range r.proxy.Log() {
		tot.Faults[e.Op+"/"+e.Fault.String()]++
	}

	rows, err := Admissions(ctx, r.recPath, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	sends, err := Sends(ctx, r.senderPath, r.limits)
	if err != nil {
		t.Fatal(err)
	}
	tot.Sends += len(sends)
	dup := false
	for _, text := range campaignTexts {
		if r.acceptedCount(text) > 1 {
			dup = true
		}
	}
	contradicted := false
	for _, c := range claims {
		if c.NotApplied && rows[c.Key].State() == Admitted {
			contradicted = true
		}
	}
	invented := false
	allUnknownAdmitted, anyUnknown := true, false
	for _, s := range sends {
		if s.Recorded && s.Admitted && rows[s.Key].State() != Admitted {
			invented = true
		}
		if s.Adopted == Admitted && rows[s.Key].State() != Admitted {
			invented = true
		}
		if !s.Recorded && !s.Released && s.Adopted == "" {
			anyUnknown = true
			if rows[s.Key].State() != Admitted {
				allUnknownAdmitted = false
			}
		}
	}
	r.stopB()
	status := r.status(r.senderPath)
	r.status(r.recPath) // B must replay
	tot.Trials++
	if dup {
		tot.Duplicates++
	}
	if contradicted {
		tot.Contradict++
	}
	if invented {
		tot.Invented++
	}
	switch status {
	case "succeeded":
		once := true
		for _, text := range campaignTexts {
			once = once && r.acceptedCount(text) == 1
		}
		if once {
			tot.ExactlyOnce++
		}
	case "failed":
		if !dup {
			tot.Failed++
		}
	case "open":
		tot.Stuck++
		if anyUnknown && allUnknownAdmitted {
			tot.StuckOnAdm++
		}
	}
}

func TestCampaign(t *testing.T) {
	trials := 4
	if v := os.Getenv("CROSSHOST_TRIALS"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			t.Fatalf("CROSSHOST_TRIALS=%q", v)
		}
		trials = n
	}
	var all []tally
	for _, p := range []Policy{PolicyNone, PolicyRelease, PolicyLookup, PolicyFence, PolicyAdopt} {
		tot := tally{Policy: p, Faults: map[string]int{}}
		for seed := int64(1); seed <= int64(trials); seed++ {
			t.Run(fmt.Sprintf("%s/seed%d", p, seed), func(t *testing.T) { trial(t, p, seed, &tot) })
		}
		t.Logf("%-7s trials=%d exactly-once=%d failed=%d stuck=%d (on admitted %d) duplicate=%d contradicted=%d invented=%d sends=%d unknown-seen=%d",
			p, tot.Trials, tot.ExactlyOnce, tot.Failed, tot.Stuck, tot.StuckOnAdm, tot.Duplicates, tot.Contradict, tot.Invented, tot.Sends, tot.Unknown)
		// Safety holds for every policy that only acts on final answers.
		if tot.Invented != 0 {
			t.Errorf("%s: invented receipts", p)
		}
		if p == PolicyNone || p == PolicyFence || p == PolicyAdopt {
			if tot.Duplicates != 0 || tot.Contradict != 0 {
				t.Errorf("%s: duplicate %d contradicted %d", p, tot.Duplicates, tot.Contradict)
			}
		}
		if p == PolicyFence && tot.Stuck != tot.StuckOnAdm {
			t.Errorf("fence: %d stuck, only %d on an admitted unknown send", tot.Stuck, tot.StuckOnAdm)
		}
		// The selected design (model F8): every trial settles once the
		// network heals. Predicted before the first run of this policy.
		if p == PolicyAdopt && tot.Stuck != 0 {
			t.Errorf("adopt: %d stuck", tot.Stuck)
		}
		all = append(all, tot)
	}
	if out := os.Getenv("CROSSHOST_OUT"); out != "" {
		b, _ := json.MarshalIndent(all, "", "  ")
		if err := os.WriteFile(out, append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
