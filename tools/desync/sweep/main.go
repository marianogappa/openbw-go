// Command sweep runs, for each replay, the tag test on the Go engine with SC:R rules, the same test against
// an external reference engine (cwal.gg's bwsim, driven by oracle.js under Node), and a unit-by-unit state
// comparison of the two engines every -step frames. It writes one JSON line per replay.
package main

import (
	"bufio"
	"cmp"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	openbw "github.com/marianogappa/openbw-go"
	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/downgrade"
	"github.com/marianogappa/openbw-go/scrrules"
)

const (
	actionSelect      = 0x09
	actionShiftSelect = 0x0a
	desyncThreshold   = 20
	maxReportedUnits  = 6
)

type config struct {
	data, node, script, wasm, pack string
	step                           int32
	noOracle, hp                   bool
}

type unitRow struct {
	Index      int    `json:"idx"`
	Type       string `json:"type"`
	Owner      int    `json:"owner"`
	X          int    `json:"x"`
	Y          int    `json:"y"`
	Completed  bool   `json:"completed"`
	Hidden     bool   `json:"hidden"`
	Order      string `json:"order,omitempty"`
	OrderState int    `json:"orderState,omitempty"`
	HP         int    `json:"hp,omitempty"`
	typeID     int
	orderID    int
	rawHP      int
	flags      int
}

func (r *unitRow) name() {
	r.Type = openbw.UnitType(r.typeID).Name()
	if r.orderID >= 0 {
		r.Order = openbw.Order(r.orderID).Name()
	}
}

func (r unitRow) key(withHP bool) [6]int {
	k := [6]int{r.typeID, r.Owner, r.X, r.Y, r.flags}
	if withHP {
		k[5] = r.rawHP
	}
	return k
}

type snapshot struct {
	frame int32
	hash  uint32
	res   [12][2]int32
	units []unitRow
}

func (s *snapshot) resources() string {
	var out []string
	for _, r := range s.res {
		out = append(out, fmt.Sprintf("%d,%d", r[0], r[1]))
	}
	return strings.Join(out, ";")
}

func (s *snapshot) byIndex() map[int]unitRow {
	m := make(map[int]unitRow, len(s.units))
	for _, u := range s.units {
		m[u.Index] = u
	}
	return m
}

// stateHash must match oracle.js: FNV-1a over each unit (sorted by index) and each player's minerals and gas.
func stateHash(units []unitRow, res [12][2]int32, withHP bool) uint32 {
	h := uint32(2166136261)
	add := func(v int) {
		h ^= uint32(int32(v))
		h *= 16777619
	}
	for _, u := range units {
		add(u.Index)
		add(u.typeID)
		add(u.Owner)
		add(u.X)
		add(u.Y)
		add(u.flags)
		if withHP {
			add(u.rawHP)
		}
	}
	for _, r := range res {
		add(int(r[0]))
		add(int(r[1]))
	}
	return h
}

type unitDiff struct {
	Kind   string   `json:"kind"`
	Ours   *unitRow `json:"ours,omitempty"`
	Oracle *unitRow `json:"oracle,omitempty"`
}

type tagTest struct {
	Count int     `json:"count"`
	First int32   `json:"first"`
	Onset int32   `json:"onset"`
	End   int32   `json:"end"`
	Error string  `json:"error,omitempty"`
	fails []int32 `json:"-"`
}

func (t *tagTest) fail(frame int32) {
	t.fails = append(t.fails, frame)
	t.Count++
	if t.First == 0 {
		t.First = frame
	}
}

func (t *tagTest) finish() {
	for i := range t.fails {
		if i+5 < len(t.fails) && t.fails[i+5]-t.fails[i] < 3000 {
			t.Onset = t.fails[i]
			break
		}
	}
}

func (t *tagTest) desynced() bool { return t.Count >= desyncThreshold }

type result struct {
	Pool         string     `json:"pool"`
	File         string     `json:"file"`
	Name         string     `json:"name"`
	Format       string     `json:"format"`
	Map          string     `json:"map"`
	GameType     int32      `json:"gameType"`
	Lobby        string     `json:"lobby"`
	Players      int        `json:"players"`
	Layout       string     `json:"layout"`
	Computer     bool       `json:"computer"`
	LMTSUnits    uint32     `json:"lmtsUnits"`
	Bullets      uint32     `json:"bullets"`
	EndFrame     int32      `json:"endFrame"`
	Minutes      float64    `json:"minutes"`
	Ours         tagTest    `json:"ours"`
	Oracle       *tagTest   `json:"oracle,omitempty"`
	Diverge      int32      `json:"diverge"`
	DivergeCount int        `json:"divergeCount,omitempty"`
	DivergeKind  string     `json:"divergeKind,omitempty"`
	DivergeUnits []unitDiff `json:"divergeUnits,omitempty"`
	ResourceDiff string     `json:"resourceDiff,omitempty"`
	Compared     int32      `json:"compared"`
	Class        string     `json:"class"`
	Error        string     `json:"error,omitempty"`
	Seconds      float64    `json:"seconds"`
}

var lobbyNames = map[int32]string{2: "melee", 3: "ffa", 4: "1v1", 5: "ctf", 6: "greed", 7: "slaughter", 8: "sudden-death", 9: "ladder", 10: "ums", 11: "team-melee", 12: "team-ffa", 13: "team-ctf", 15: "tvb"}

func raceLetter(r bwgame.Race) string {
	switch r {
	case bwgame.RaceZerg:
		return "Z"
	case bwgame.RaceTerran:
		return "T"
	case bwgame.RaceProtoss:
		return "P"
	}
	return "?"
}

func cleanName(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if r < 0x20 {
			return -1
		}
		return r
	}, s))
}

func describe(res *result, f *bwgame.ReplayFunctions) {
	st, rs := f.State(), f.ReplayState()
	res.Map = cleanName(rs.MapName)
	res.GameType = rs.GameType
	res.Lobby = cmp.Or(lobbyNames[rs.GameType], strconv.Itoa(int(rs.GameType)))
	res.EndFrame = rs.EndFrame
	res.Minutes = float64(rs.EndFrame) / 23.81 / 60
	for i := range 12 {
		if rs.SlotController[i] == 1 {
			res.Computer = true
		}
	}
	forces := map[int32]string{}
	var order []int32
	for i := range 8 {
		p := st.Players[i]
		if p.Controller == bwgame.PlayerControllerComputer || p.Controller == bwgame.PlayerControllerComputerGame {
			res.Computer = true
		}
		if p.Controller != bwgame.PlayerControllerOccupied && p.Controller != bwgame.PlayerControllerComputer {
			continue
		}
		res.Players++
		if _, ok := forces[p.Force]; !ok {
			order = append(order, p.Force)
		}
		forces[p.Force] += raceLetter(p.Race)
	}
	if rs.GameType == 15 || rs.GameType >= 11 && rs.GameType <= 13 {
		var parts []string
		for _, fo := range order {
			parts = append(parts, forces[fo])
		}
		res.Layout = strings.Join(parts, "v")
	} else {
		var all string
		for _, fo := range order {
			all += forces[fo]
		}
		res.Layout = fmt.Sprintf("%dp:%s", res.Players, all)
	}
	if res.Players == 2 {
		var all string
		for _, fo := range order {
			all += forces[fo]
		}
		if len(all) == 2 {
			res.Layout = all[:1] + "v" + all[1:]
		}
	}
}

func ourSnapshot(st *bwgame.State, withHP bool) snapshot {
	s := snapshot{frame: st.CurrentFrame, units: make([]unitRow, 0, 512)}
	for p := range 12 {
		s.res[p] = [2]int32{st.CurrentMinerals[p], st.CurrentGas[p]}
	}
	add := func(u *bwgame.Unit, hidden bool) {
		r := unitRow{Index: int(u.Index), typeID: int(u.UnitType.ID), Owner: int(u.Owner), X: int(u.Position.X), Y: int(u.Position.Y), Hidden: hidden,
			Completed: u.StatusFlags&bwgame.UnitStatusFlagCompleted != 0, OrderState: int(u.OrderState), HP: int(u.Hp.RawValue >> 8), rawHP: int(u.Hp.RawValue)}
		r.orderID = -1
		if u.OrderType != nil {
			r.orderID = int(u.OrderType.ID)
		}
		if r.Completed {
			r.flags |= 1
		}
		if hidden {
			r.flags |= 2
		}
		s.units = append(s.units, r)
	}
	for u := range st.VisibleUnits.All() {
		add(u, false)
	}
	for u := range st.HiddenUnits.All() {
		add(u, true)
	}
	slices.SortFunc(s.units, func(a, b unitRow) int { return a.Index - b.Index })
	s.hash = stateHash(s.units, s.res, withHP)
	return s
}

func parseOracle(line string) (resources string, units map[int]unitRow, err error) {
	resources, rest, _ := strings.Cut(line, "|")
	units = make(map[int]unitRow, 512)
	for _, r := range strings.Split(rest, ";") {
		if r == "" {
			continue
		}
		var v [7]int
		for i, field := range strings.SplitN(r, ",", 7) {
			if v[i], err = strconv.Atoi(field); err != nil {
				return "", nil, err
			}
		}
		u := unitRow{Index: v[0], typeID: v[1], Owner: v[2], X: v[3], Y: v[4], flags: v[5], Completed: v[5]&1 != 0, Hidden: v[5]&2 != 0, orderID: -1, rawHP: v[6], HP: v[6] >> 8}
		units[u.Index] = u
	}
	return resources, units, nil
}

func diffKind(a, b *unitRow) string {
	switch {
	case a == nil:
		return "oracle-only"
	case b == nil:
		return "ours-only"
	case a.typeID != b.typeID:
		return "type"
	case a.Owner != b.Owner:
		return "owner"
	case a.rawHP != b.rawHP && a.X == b.X && a.Y == b.Y && a.flags == b.flags:
		return "hp"
	case a.flags != b.flags:
		if a.flags&2 != b.flags&2 {
			return "hidden"
		}
		return "completed"
	}
	return "position"
}

func compare(res *result, snap snapshot, oracleRes string, oracle map[int]unitRow, withHP bool) bool {
	ours := struct {
		frame     int32
		resources string
		units     map[int]unitRow
	}{snap.frame, snap.resources(), snap.byIndex()}
	var idx []int
	for i, u := range ours.units {
		if o, ok := oracle[i]; !ok || o.key(withHP) != u.key(withHP) {
			idx = append(idx, i)
		}
	}
	for i := range oracle {
		if _, ok := ours.units[i]; !ok {
			idx = append(idx, i)
		}
	}
	resDiff := oracleRes != "" && oracleRes != ours.resources
	if len(idx) == 0 && !resDiff {
		return false
	}
	slices.Sort(idx)
	res.Diverge = ours.frame
	res.DivergeCount = len(idx)
	if resDiff {
		res.ResourceDiff = resourceDiff(ours.resources, oracleRes)
	}
	kinds := map[string]bool{}
	for n, i := range idx {
		var a, b *unitRow
		if u, ok := ours.units[i]; ok {
			u.name()
			a = &u
		}
		if o, ok := oracle[i]; ok {
			o.name()
			b = &o
		}
		k := diffKind(a, b)
		kinds[k] = true
		if n < maxReportedUnits {
			res.DivergeUnits = append(res.DivergeUnits, unitDiff{Kind: k, Ours: a, Oracle: b})
		}
	}
	if len(idx) == 0 {
		kinds["resources"] = true
	}
	res.DivergeKind = strings.Join(slices.Sorted(func(yield func(string) bool) {
		for k := range kinds {
			if !yield(k) {
				return
			}
		}
	}), "+")
	return true
}

func resourceDiff(ours, oracle string) string {
	a, b := strings.Split(ours, ";"), strings.Split(oracle, ";")
	var out []string
	for p := range min(len(a), len(b)) {
		if a[p] != b[p] {
			out = append(out, fmt.Sprintf("p%d ours %s oracle %s", p, a[p], b[p]))
		}
	}
	return strings.Join(out, "; ")
}

type oracleProc struct {
	cmd    *exec.Cmd
	in     *bufio.Writer
	stdin  io.WriteCloser
	out    *bufio.Scanner
	endFrm int32
}

func startOracle(cfg config, path string, unitPool uint) (*oracleProc, error) {
	cmd := exec.Command(cfg.node, "--max-old-space-size=2048", cfg.script, cfg.wasm, cfg.pack, path, strconv.FormatUint(uint64(unitPool), 10))
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	cmd.Stderr = io.Discard
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	sc := bufio.NewScanner(stdout)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	p := &oracleProc{cmd: cmd, in: bufio.NewWriterSize(stdin, 1<<16), stdin: stdin, out: sc}
	if !sc.Scan() {
		p.close()
		return nil, fmt.Errorf("oracle: no output")
	}
	line := sc.Text()
	if rest, ok := strings.CutPrefix(line, "ready "); ok {
		end, _ := strconv.Atoi(rest)
		p.endFrm = int32(end)
		return p, nil
	}
	p.close()
	return nil, fmt.Errorf("oracle: %s", line)
}

func (p *oracleProc) close() {
	p.stdin.Close()
	p.cmd.Process.Kill()
	p.cmd.Wait()
}

func run(cfg config, global *bwgame.GlobalState, pool, path string) (res result) {
	start := time.Now()
	res = result{Pool: pool, File: path, Name: strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)), Diverge: -1}
	var st *bwgame.State
	defer func() {
		if r := recover(); r != nil {
			res.Error = fmt.Sprint(r)
			if st != nil {
				res.Error = fmt.Sprintf("frame %d: %v", st.CurrentFrame, r)
			}
		}
		res.Ours.finish()
		if res.Oracle != nil {
			res.Oracle.finish()
		}
		res.Class = classify(&res)
		res.Seconds = time.Since(start).Seconds()
	}()
	data, err := os.ReadFile(path)
	if err != nil {
		res.Error = err.Error()
		return res
	}
	res.Format = downgrade.SourceFormat(data)
	prepared, rules, err := scrrules.Prepare(data, true)
	if err != nil {
		res.Error = "downgrade: " + err.Error()
		return res
	}
	res.LMTSUnits, res.Bullets = prepared.Settings.Limits.Units, prepared.Settings.Limits.Bullets
	st = bwgame.NewState(global, bwgame.NewGameState())
	st.Game.Rules = rules
	f := bwgame.NewReplayFunctions(st, &bwgame.ActionState{}, &bwgame.ReplayState{})

	var oracle *oracleProc
	if !cfg.noOracle {
		res.Oracle = &tagTest{}
		if oracle, err = startOracle(cfg, path, rules.ObjectLimits().Units); err != nil {
			res.Oracle.Error = err.Error()
			oracle = nil
		}
	}

	var diverged atomic.Bool
	snaps := make(chan snapshot, 256)
	readerDone := make(chan struct{})
	if oracle != nil {
		defer func() {
			oracle.close()
			<-readerDone
		}()
		go func() {
			defer close(readerDone)
			for oracle.out.Scan() {
				line := oracle.out.Text()
				kind, rest, _ := strings.Cut(line, " ")
				frameStr, payload, _ := strings.Cut(rest, " ")
				frame, _ := strconv.Atoi(frameStr)
				switch kind {
				case "d":
					ours := <-snaps
					if diverged.Load() {
						continue
					}
					if payload == "end" {
						continue
					}
					res.Compared = ours.frame
					if payload == "=" {
						continue
					}
					resources, units, err := parseOracle(payload)
					if err != nil {
						res.Oracle.Error = "parse: " + err.Error()
						diverged.Store(true)
						continue
					}
					res.Compared = ours.frame
					if compare(&res, ours, resources, units, cfg.hp) {
						diverged.Store(true)
					}
				case "c":
					if payload == "1" {
						res.Oracle.fail(int32(frame))
					}
				case "e":
					res.Oracle.End = int32(frame)
					return
				}
			}
		}()
	}

	send := func(format string, args ...any) {
		fmt.Fprintf(oracle.in, format, args...)
	}
	f.BeforeAction = func(owner, actionID int32, payload []byte) {
		if actionID != actionSelect && actionID != actionShiftSelect || len(payload) == 0 {
			return
		}
		n := int(payload[0])
		if len(payload) < 1+2*n {
			return
		}
		bad := false
		var idx []string
		for i := range n {
			tag := uint16(payload[1+2*i]) | uint16(payload[2+2*i])<<8
			if f.UnitTagIndex(tag) == 0 {
				continue
			}
			idx = append(idx, strconv.Itoa(int(f.UnitTagIndex(tag))-1))
			if u := f.UnitByTag(tag); u == nil || n > 1 && u.Owner != owner {
				bad = true
			}
		}
		if bad {
			res.Ours.fail(st.CurrentFrame)
		}
		if oracle != nil && len(idx) > 0 {
			multi := 0
			if n > 1 {
				multi = 1
			}
			send("c %d %d %d %s\n", st.CurrentFrame, owner, multi, strings.Join(idx, " "))
		}
	}
	if err := f.LoadReplayData(prepared.Loadable); err != nil {
		res.Error = "load: " + err.Error()
		return res
	}
	describe(&res, f)
	for !f.IsDone() {
		if oracle != nil && st.CurrentFrame%cfg.step == 0 && !diverged.Load() {
			snap := ourSnapshot(st, cfg.hp)
			snaps <- snap
			hp := 0
			if cfg.hp {
				hp = 1
			}
			send("d %d %d %d\n", st.CurrentFrame, snap.hash, hp)
			if st.CurrentFrame == 0 {
				oracle.in.Flush()
			}
		}
		if err := f.NextFrame(); err != nil {
			res.Error = fmt.Sprintf("engine at frame %d: %v", st.CurrentFrame, err)
			break
		}
		if oracle != nil && st.CurrentFrame%64 == 0 {
			oracle.in.Flush()
		}
	}
	res.Ours.End = st.CurrentFrame
	if oracle != nil {
		send("e\n")
		oracle.in.Flush()
		oracle.stdin.Close()
		<-readerDone
		if res.Oracle.End == 0 && res.Oracle.Error == "" {
			res.Oracle.Error = "oracle stopped early"
		}
	}
	return res
}

func classify(r *result) string {
	if r.Error != "" {
		return "load-failure"
	}
	if r.Oracle == nil {
		if r.Ours.desynced() {
			return "ours-desynced"
		}
		return "ours-clean"
	}
	if r.Oracle.Error != "" {
		if r.Ours.desynced() {
			return "oracle-failure/ours-desynced"
		}
		return "oracle-failure/ours-clean"
	}
	ours, theirs := r.Ours.desynced(), r.Oracle.desynced()
	oursOnset, theirOnset := cmp.Or(r.Ours.Onset, r.Ours.First), cmp.Or(r.Oracle.Onset, r.Oracle.First)
	switch {
	case !ours && !theirs && r.Diverge < 0:
		return "clean"
	case !ours && !theirs:
		return "diverge-both-pass"
	case ours && theirs && (r.Diverge < 0 || r.Diverge > max(oursOnset, theirOnset)):
		return "shared-desync"
	case ours && r.Ours.Count >= 3*r.Oracle.Count:
		return "ours-wrong"
	case theirs && r.Oracle.Count >= 3*r.Ours.Count:
		return "oracle-wrong"
	}
	return "both-wrong"
}

func readList(path string) ([][2]string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var out [][2]string
	for _, line := range strings.Split(string(data), "\n") {
		if line = strings.TrimSpace(line); line == "" {
			continue
		}
		pool, file, ok := strings.Cut(line, "\t")
		if !ok {
			pool, file = "", line
		}
		out = append(out, [2]string{pool, file})
	}
	return out, nil
}

func main() {
	var cfg config
	var step int
	flag.StringVar(&cfg.data, "data", cmp.Or(os.Getenv("OPENBW_DATA"), "testdata/bwdata"), "game data directory")
	flag.StringVar(&cfg.node, "node", "node", "Node.js binary")
	flag.StringVar(&cfg.script, "oracle-js", "tools/desync/sweep/oracle.js", "oracle driver script")
	flag.StringVar(&cfg.wasm, "oracle-wasm", os.Getenv("SWEEP_ORACLE_WASM"), "reference engine wasm (bwsim.wasm)")
	flag.StringVar(&cfg.pack, "oracle-data", os.Getenv("SWEEP_ORACLE_DATA"), "reference engine data (sim.pack.gz or a directory)")
	flag.BoolVar(&cfg.noOracle, "no-oracle", false, "run the tag test only")
	flag.BoolVar(&cfg.hp, "hp", false, "also compare hit points (finds the divergence earlier, in fights)")
	flag.IntVar(&step, "step", 4, "frames between state comparisons")
	list := flag.String("list", "", "file of replays, one per line, optionally \"pool<TAB>path\"")
	pool := flag.String("pool", "", "pool label for replays given as arguments")
	workers := flag.Int("workers", runtime.NumCPU(), "replays in parallel")
	outPath := flag.String("out", "", "JSONL output (default stdout); existing rows are skipped on rerun")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: sweep [-list file | -pool p replay.rep...] [-out rows.jsonl] [-oracle-wasm bwsim.wasm -oracle-data sim.pack.gz | -no-oracle]")
		flag.PrintDefaults()
	}
	flag.Parse()
	cfg.step = int32(step)
	if !cfg.noOracle && (cfg.wasm == "" || cfg.pack == "") {
		fmt.Fprintln(os.Stderr, "sweep: -oracle-wasm and -oracle-data are required unless -no-oracle")
		os.Exit(2)
	}
	var jobs [][2]string
	if *list != "" {
		var err error
		if jobs, err = readList(*list); err != nil {
			fmt.Fprintln(os.Stderr, "sweep:", err)
			os.Exit(1)
		}
	}
	for _, a := range flag.Args() {
		jobs = append(jobs, [2]string{*pool, a})
	}
	if len(jobs) == 0 {
		flag.Usage()
		os.Exit(2)
	}
	out := os.Stdout
	if *outPath != "" {
		done := map[string]bool{}
		if data, err := os.ReadFile(*outPath); err == nil {
			for _, line := range strings.Split(string(data), "\n") {
				var r result
				if json.Unmarshal([]byte(line), &r) == nil {
					done[r.File] = true
				}
			}
		}
		jobs = slices.DeleteFunc(jobs, func(j [2]string) bool { return done[j[1]] })
		var err error
		if out, err = os.OpenFile(*outPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "sweep:", err)
			os.Exit(1)
		}
		defer out.Close()
	}

	size := func(path string) int64 {
		if fi, err := os.Stat(path); err == nil {
			return fi.Size()
		}
		return 0
	}
	slices.SortStableFunc(jobs, func(a, b [2]string) int { return cmp.Compare(size(b[1]), size(a[1])) })

	queue := make(chan [2]string)
	var mu sync.Mutex
	var wg sync.WaitGroup
	var finished atomic.Int32
	for range *workers {
		global, err := bwgame.GlobalInitFromDirectory(cfg.data)
		if err != nil {
			fmt.Fprintln(os.Stderr, "sweep:", err)
			os.Exit(1)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := range queue {
				r := run(cfg, global, j[0], j[1])
				line, _ := json.Marshal(r)
				mu.Lock()
				out.Write(append(line, '\n'))
				mu.Unlock()
				n := finished.Add(1)
				fmt.Fprintf(os.Stderr, "\r%d/%d %s %s          ", n, len(jobs), r.Class, r.Name)
			}
		}()
	}
	for _, j := range jobs {
		queue <- j
	}
	close(queue)
	wg.Wait()
	fmt.Fprintln(os.Stderr)
}
