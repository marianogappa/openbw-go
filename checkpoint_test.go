package openbw

import (
	"bytes"
	"errors"
	"fmt"
	"hash/fnv"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/marianogappa/openbw-go/bwgame"
)

func eventString(e Event) string { return fmt.Sprintf("%T %+v", e, e) }

type checkpointedRun struct {
	events  []string
	cps     [][]byte
	at      []int
	final   []byte
	hash    uint64
	endSeen int32
}

func runWithCheckpoints(t *testing.T, replay []byte, opts Options, frames []int32) checkpointedRun {
	t.Helper()
	g, err := Open(replay, opts)
	if err != nil {
		t.Fatal(err)
	}
	var r checkpointedRun
	next := 0
	for e := range g.Events() {
		r.events = append(r.events, eventString(e))
		if _, tick := e.(*Tick); tick && next < len(frames) && g.Frame() >= frames[next] {
			cp, err := g.Checkpoint()
			if err != nil {
				t.Fatalf("checkpoint at frame %d: %v", g.Frame(), err)
			}
			r.cps, r.at = append(r.cps, cp), append(r.at, len(r.events))
			next++
		}
	}
	if err := g.Err(); err != nil {
		t.Fatal(err)
	}
	if r.final, err = g.Checkpoint(); err != nil {
		t.Fatalf("checkpoint at the end: %v", err)
	}
	r.hash, r.endSeen = bwgame.StateHash(g.st), g.Frame()
	return r
}

func resumeToEnd(t *testing.T, replay []byte, opts Options, cp []byte) ([]string, []byte, uint64) {
	t.Helper()
	g, err := Resume(replay, opts, cp)
	if err != nil {
		t.Fatal(err)
	}
	var events []string
	for e := range g.Events() {
		events = append(events, eventString(e))
	}
	if err := g.Err(); err != nil {
		t.Fatal(err)
	}
	final, err := g.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	return events, final, bwgame.StateHash(g.st)
}

func checkpointTestOptions(t *testing.T) Options {
	return Options{Data: testData(t), Kinds: DefaultKinds | KindCommandResult, TickEvery: 24, MaxFrame: testMaxFrame}
}

func TestResumeGivesTheSameEventsAndState(t *testing.T) {
	forEachReplay(t, func(t *testing.T, replay []byte) {
		opts := checkpointTestOptions(t)
		straight := runWithCheckpoints(t, replay, opts, []int32{1, testMaxFrame / 3, 2 * testMaxFrame / 3})
		if len(straight.cps) == 0 {
			t.Fatal("no checkpoint taken")
		}
		for i, cp := range straight.cps {
			frame, err := CheckpointFrame(cp)
			if err != nil {
				t.Fatal(err)
			}
			events, final, hash := resumeToEnd(t, replay, opts, cp)
			want := straight.events[straight.at[i]:]
			if !slices.Equal(events, want) {
				t.Fatalf("resumed at frame %d: events differ from playing on (%d vs %d)%s", frame, len(events), len(want), firstDiff(events, want))
			}
			if hash != straight.hash || !bytes.Equal(final, straight.final) {
				t.Fatalf("resumed at frame %d: final state differs", frame)
			}
		}
	})
}

func firstDiff(a, b []string) string {
	for i := range min(len(a), len(b)) {
		if a[i] != b[i] {
			return fmt.Sprintf("\n got: %s\nwant: %s", a[i], b[i])
		}
	}
	return ""
}

func TestCheckpointIsCanonical(t *testing.T) {
	forEachReplay(t, func(t *testing.T, replay []byte) {
		opts := Options{Data: testData(t), Kinds: NoKinds}
		take := func() []byte {
			g, err := Open(replay, opts)
			if err != nil {
				t.Fatal(err)
			}
			if err := g.AdvanceTo(testMaxFrame / 2); err != nil {
				t.Fatal(err)
			}
			cp, err := g.Checkpoint()
			if err != nil {
				t.Fatal(err)
			}
			return cp
		}
		if !bytes.Equal(take(), take()) {
			t.Fatal("two runs to the same frame give different checkpoints")
		}
	})
}

func TestResumeWithOtherKinds(t *testing.T) {
	forEachReplay(t, func(t *testing.T, replay []byte) {
		data := testData(t)
		full := Options{Data: data, Kinds: DefaultKinds | KindCommandResult, TickEvery: 24, MaxFrame: testMaxFrame}
		g, err := Open(replay, Options{Data: data, Kinds: NoKinds, MaxFrame: testMaxFrame})
		if err != nil {
			t.Fatal(err)
		}
		if err := g.AdvanceTo(testMaxFrame / 2); err != nil {
			t.Fatal(err)
		}
		cp, err := g.Checkpoint()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Resume(replay, full, cp); !errors.Is(err, ErrCheckpointMismatch) {
			t.Fatalf("command results from a checkpoint without them: got %v", err)
		}
		withCmd := runWithCheckpoints(t, replay, full, []int32{testMaxFrame / 2})
		g2, err := Resume(replay, Options{Data: data, Kinds: NoKinds, MaxFrame: testMaxFrame}, withCmd.cps[0])
		if err != nil {
			t.Fatal(err)
		}
		if err := g2.AdvanceTo(testMaxFrame); err != nil {
			t.Fatal(err)
		}
		if bwgame.StateHash(g2.st) != withCmd.hash {
			t.Fatal("resuming with fewer kinds changed the game")
		}
	})
}

func TestCheckpointRefusals(t *testing.T) {
	forEachReplay(t, func(t *testing.T, replay []byte) {
		data := testData(t)
		g, err := Open(replay, Options{Data: data})
		if err != nil {
			t.Fatal(err)
		}
		refused := false
		for range g.Events() {
			_, err := g.Checkpoint()
			refused = errors.Is(err, ErrNotCheckpointable)
			break
		}
		if !refused {
			t.Fatal("checkpoint allowed with events still buffered")
		}
		for _, bad := range [][]byte{nil, []byte("OBWCKPT1"), []byte("not a checkpoint at all, really")} {
			if _, err := Resume(replay, Options{Data: data}, bad); !errors.Is(err, ErrCheckpointMismatch) {
				t.Fatalf("garbage checkpoint: got %v", err)
			}
		}
	})
}

func TestResumeRefusesAnotherReplay(t *testing.T) {
	var replays [][]byte
	for _, path := range testReplays {
		if b, err := os.ReadFile(filepath.Join(replaysDir(), path)); err == nil {
			replays = append(replays, b)
		}
	}
	if len(replays) < 2 {
		t.Skip("needs two replays")
	}
	data := testData(t)
	g, err := Open(replays[0], Options{Data: data, Kinds: NoKinds})
	if err != nil {
		t.Fatal(err)
	}
	cp, err := g.Checkpoint()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Resume(replays[1], Options{Data: data, Kinds: NoKinds}, cp); !errors.Is(err, ErrCheckpointMismatch) {
		t.Fatalf("got %v", err)
	}
}

// TestCheckpointSweep resumes many replays from a frame picked from each one's name and checks the game
// ends in exactly the state of playing straight through. OPENBW_CHECKPOINT_SWEEP is a folder of replays;
// OPENBW_CHECKPOINT_SWEEP_N caps how many are tried (default 100).
func TestCheckpointSweep(t *testing.T) {
	dir := os.Getenv("OPENBW_CHECKPOINT_SWEEP")
	if dir == "" {
		t.Skip("OPENBW_CHECKPOINT_SWEEP not set")
	}
	limit := 100
	if n, err := strconv.Atoi(os.Getenv("OPENBW_CHECKPOINT_SWEEP_N")); err == nil {
		limit = n
	}
	var paths []string
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.EqualFold(filepath.Ext(p), ".rep") {
			paths = append(paths, p)
		}
		return nil
	})
	slices.Sort(paths)
	if len(paths) > limit {
		paths = paths[:limit]
	}
	data := testData(t)
	opts := Options{Data: data, Kinds: NoKinds}
	var mu sync.Mutex
	var failed, tried, skipped int
	sem := make(chan struct{}, max(1, runtime.NumCPU()/2))
	var wg sync.WaitGroup
	for _, p := range paths {
		wg.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()
			replay, err := os.ReadFile(p)
			if err != nil {
				return
			}
			g, err := Open(replay, opts)
			if err != nil {
				mu.Lock()
				skipped++
				mu.Unlock()
				return
			}
			h := fnv.New32a()
			h.Write([]byte(filepath.Base(p)))
			at := int32(h.Sum32() % uint32(max(1, g.EndFrame())))
			if err := g.AdvanceTo(at); err != nil {
				mu.Lock()
				skipped++
				mu.Unlock()
				return
			}
			cp, err := g.Checkpoint()
			if err == nil {
				err = g.AdvanceTo(g.EndFrame())
			}
			var want, got []byte
			if err == nil {
				want, err = g.Checkpoint()
			}
			if err == nil {
				var r *Game
				if r, err = Resume(replay, opts, cp); err == nil {
					if err = r.AdvanceTo(r.EndFrame()); err == nil {
						got, err = r.Checkpoint()
					}
				}
			}
			mu.Lock()
			defer mu.Unlock()
			tried++
			if err != nil || !bytes.Equal(got, want) {
				failed++
				t.Errorf("%s resumed at frame %d: %v (states equal: %v)", filepath.Base(p), at, err, bytes.Equal(got, want))
			}
		})
	}
	wg.Wait()
	t.Logf("%d replays resumed, %d differed, %d skipped (engine error before the checkpoint)", tried, failed, skipped)
}
