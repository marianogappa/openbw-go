# Desync triage (2026-11-17)

Engine at `b637cd6` (root causes 1-6 of [desync.md](desync.md) fixed), SC:R rules. 1,096 replays: 500 ladder 1v1, 369 from one player's own folder, 227 ShieldBattery. Each game gets the tag test and a frame-by-frame comparison with cwal.gg's bwsim (the "oracle"). Rows: `desync-triage/rows.jsonl` (all games), `desync-triage/rows-hp.jsonl` (problem games again with `-hp`), sample list: `desync-triage/sample.tsv`.

## Method

`tools/desync/sweep` runs, for each replay:

- **Tag test** (as `gotags -scr-rules`): 20 or more inconsistent selections means desynced. `onset` is the first of 6 misses within 3,000 frames.
- **Oracle tag test**: the same selections checked against bwsim's units at the same frame. bwsim exposes no generation, so it checks only that the slot holds a live unit (hp > 0) and, for multi-selections, the owner.
- **State comparison**: every 4 frames, every unit (index, type, owner, position, completed, hidden) and each player's minerals and gas, by hash, with a full diff at the first mismatch. `-hp` also compares hit points, which finds fight divergences 10-100 frames earlier.

Classes: `clean` (same state to the end, both pass), `ours-wrong` (we fail, oracle passes, or we fail with 3x its misses), `oracle-wrong` (the reverse), `both-wrong`, `shared-desync` (both fail and the states are still identical at both onsets: the bug is in both engines, so the oracle cannot localise it), `diverge-both-pass` (state differs, both pass the tag test), `load-failure`, `oracle-failure/*` (bwsim cannot read the replay).

The oracle is not ground truth. It fails all Top vs Bottom team games (below) and cannot read 1.18-1.20 replays.

## Rates before any further fix

| Pool | Loaded | Ours desynced (tag test) | Same state as oracle to the end |
|---|---|---|---|
| Ladder 1v1 (9 maps x 6 matchups) | 500/500 | **2 (0.4%)** | 494/500 |
| ShieldBattery 1v1 | 176/177 | **3 (1.7%)** | 173/176 |
| ShieldBattery 2v2 (Top vs Bottom) | 50/50 | **4 (8%)**, all cluster E | 3/50 (oracle wrong in 42) |
| Own: 1v1 and 2-player | 100/101 | **0** | 41/44 the oracle can read |
| Own: Melee lobby / FFA, 3-8 players | 104/104 | **36 (35%)** | 71/104 |
| Own: Top vs Bottom teams | 105/105 | **9 (9%)** | 1/57 (oracle wrong in 52) |
| Own: UMS | 9/14 | 0 | oracle cannot read them |

Own folder: 51 of 369 fail to load (41 computer AI, 5 UMS trigger condition 4, 4 UMS "rescue passive"; 1 is a Go engine crash, cluster G). None is 1.16-era. bwsim cannot read 113 of the own replays (92 in 1.18-1.20 format, 21 early 1.21), so those get the tag test only.

## Clusters, by games where our engine is wrong

| # | Cluster | Games | Who is wrong |
|---|---|---|---|
| A | 8-player Melee/FFA (Big Game Hunters): sustained desync that both engines share | 25 | both (shared) |
| B | Nuclear launch: first divergence is a Nuclear Missile | 10 (5 ours-only, 5 after a shared onset) | ours |
| C | Top vs Bottom team games, borderline tag failures (oracle unusable) | 9 | ours, unconfirmed |
| D | Air-unit damage drift in long 1v1 games | 5 | ours |
| E | ShieldBattery 2v2 on Anaconda 1.2 / Nostalgic 0.99: wrong start locations from frame 10 | 4 | both (shared) |
| F | Unit pool capped at 1,700 (SC:R `LMTS` allows 3,400) | 4 | ours |
| G | Engine crashes mid-game | 2 | ours |
| H | Control groups 10+ rejected | 1 (9 games use them) | ours |
| I | Oracle-only: Top vs Bottom team alliances | 94 | oracle |

### A. 8-player Melee/FFA shared desync (25 games)

Signature: Big Game Hunters, 5-8 players, Melee lobby or FFA, mostly over 30,000 frames. Both engines fail the tag test from the same frame, and the unit states are still identical there; they diverge later from each other (often on a Nuclear Missile, see B). This is the "Remaining: Melee-lobby team games" cluster of desync.md. bwsim shares the bug, so it is probably inherited from OpenBW's logic. The oracle cannot help: use the tag test and `teamprobe`/`unitlog`.

| Replay (own folder) | Players | End | Ours misses @ first / onset | Oracle |
|---|---|---|---|---|
| 234855,(8)Big Game Hunters | 8p PZTZPZZP | 37,256 | 2,932 @ 3,504 / 6,002 | 2,809 @ same |
| 215608,(8)Big Game Hunters (1) | 8p | 62,446 | 2,018 @ 3,279 / 18,710 | 1,094 @ same |
| 190717,(8)Big Game Hunters | 8p | 58,900 | 2,168 @ 18,197 | 1,430 @ same |
| 200712,(8)Big Game Hunters (1) | 8p | 35,236 | 1,138 @ 6,658 / 16,282 | 968 @ same |
| 152056-(8)Big Game Hunters | 5p FFA | 60,155 | 1,326 @ 20,338 | 1,181 @ same |

Hypothesis: as in desync.md (234855): defeated or leaving players' units and larvae (receding creep, `make_unit_neutral`) behave differently, or a fight mechanic only reached in 8-player games. Start with 234855 at frames 3,500-6,000.

### B. Nuclear launch (10 games)

Signature: the first state difference is a Nuclear Missile. Either ours launched it (order NukeLaunch, visible above its silo) while SC:R still has it hidden in the silo, or ours still has the missile at orderState 6 (impact) when SC:R has removed it. All are 5-8 player Big Game Hunters games with many Terrans.

| Replay | First divergence | Detail |
|---|---|---|
| 221736,(0)Big Game Hunters | 26,268 | missile idx 1429 (p0) launched in ours, hidden in silo in oracle; ours 403 misses, oracle 13 |
| 221450,(8)Big Game Hunters | 32,772 | 2 missiles (p5) launched in ours, hidden in oracle; Ghost (NukeTrack) 8 px apart |
| 170845,(8)Big Game Hunters | 27,896 | ours-only missile (p0) at state 6, (1236,1761); ours 1,006 misses, oracle 11 |
| 114954,(8)Big Game Hunters | 31,104 | ours-only missile (p5) at state 6; ours 3,319, oracle 45 |
| 185717,(8)Big Game Hunters | 29,052 | ours-only missile (p1) at state 6 |

Hypothesis: two candidates. (1) Which silo's missile a Ghost launches: SC:R picks another silo (iteration order of the player's units or silos), so the wrong missile leaves. (2) Missile removal at impact a few frames late (state 6). Check BW's `NukeTrack`/`NukeLaunch`/`NukeUnit` and the silo search in OpenBW.

### C. Top vs Bottom teams, borderline (9 games)

Signature: Big Game Hunters Top vs Bottom 3v3/4v3, ours fails with 20-112 misses (onset 5,000-28,000), except 184431 (758). bwsim is wrong in all these games (I), so it cannot confirm.

Examples: 184431-(8)Big Game Hunters (758 misses, first 5,270, onset 10,895); 164043- (8)Big Game Hunters (112, onset 28,253); 160909- (8)Big Game Hunters (65, 1.18-1.20 format); 232829, (8)Big Game Hunters (30, onset 16,781); 172751-(1)Hunters KeSPA 1 (36, onset 12,886).

Hypothesis: the same mechanism as A at a lower rate (fewer players, shorter games), as desync.md found before root cause 5. Start with 184431.

**Result (2026-11-17): 6 of the 9 are not desynced, and the other 3 are shared with bwsim.**

- **Command latency, not desync.** In 6 games (172751, 3v3 bgh no e podes matar, 232829, 192523, 212221, 164313) every inconsistent tag is a unit that died 0-12 frames before the command: the player selected it while it was alive, and the command ran after the latency. Not one tag in these games, over 29,000-56,000 frames, points to a reused slot (another generation or another player), which a real divergence produces within seconds. These custom games use a higher latency than ladder: in the 204 Top vs Bottom games without such a tag, the gap is 0-12 frames (mostly 0-8); in the 500 ladder games it is 0-7 (mostly 0-1). `gotags -grace 12` does not count these tags (see "Tool"). On all 1,044 loadable games of the sample it changes: own Top vs Bottom 9 → 3 desynced, own Melee lobby/FFA 36 → 30 (192432, 194346, 204753, 210252, 195905, 221640), ladder 2 → 2, ShieldBattery 7 → 7. No game goes from clean to desynced.
- **Shared with bwsim.** bwsim, with the Top vs Bottom alliance and vision commands injected at frame 0 (local experiment), has exactly our state, hit points included, every 4 frames: 184431 to frame 20,504, 164043 and 234839 to the end. So our Top vs Bottom rule matches bwsim with alliances, and the remaining divergence is in logic both engines share, like A. 160909 (1.18-1.20 format) cannot be checked.
- **The real onsets are late.** 184431 at 20,190 (not 10,895), 164043 at 51,592, 160909 at 25,330. Each time SC:R has a free unit slot that OpenBW does not have yet: in 184431 a slot freed by a Dragoon killed at 20,132 is already reused by a Zergling of player 1 at 20,148; in 164043 SC:R gives Dragoons of player 0 the fresh slots that OpenBW gives to Interceptors of player 4 (50,309-50,944); in 160909 Photon Cannons die earlier in SC:R. So either units die earlier in SC:R fights or their slots are freed sooner. The same lead applies to A.

**Slot-reuse lead (2026-11-17): rejected as a general rule.** Baseline on main with `-grace 12` (1,044 loadable games): ladder 2/500, ShieldBattery 3/226, own Top vs Bottom (game type 15, any player count) 4/155, other own games 28/163. Variants under SC:R rules, on 8 cluster A/C games (all onsets got earlier, none fixed):

| Variant | Effect |
|---|---|
| Free a dead unit's slot when its main image ends (overlays such as building explosions go to a lone sprite) | 184431 onset 20,190 → 7,692, 164043 51,592 → 10,071, 160909 25,330 → 6,350 |
| Freed slots at the front of the free list (not second) | every game desyncs by frame 1,668-5,050 |
| Dead-unit list: push front / push back (not second) | onsets 8,075-16,164 / 10,545-16,620 |
| Kill a defeated player's larvae (all, or without hatchery) | 234855 onset 6,002 → 5,140 |
| Train Interceptor only on the first selected carrier | 215608, 164043, 190717 onsets 14,972-23,912 |

So the 1.16 rules for when and where a slot returns are right. What the tags do show (`slothist`, below):

- 234855: exactly one extra recycled slot between frames 5,834 and 5,929 explains every tag to 6,300 (p3 then selects its own larva in slot 3,000, p2 its SCV in slot 3,063 generation 2). The likely one is p1's orphan larva in slot 3,063 (hatchery dead at 4,821, ours kills it off creep at 6,517); p1's other orphan larva probably lives to about 6,487 in both. p1 is defeated at 5,861. Larvae wander on the creep of p3's new hatchery placed on p1's old spot at 5,017.
- 190717: SC:R has p5 probes in slots 2,519 and 2,492. That needs p1's Siege Tank (and turret) not created at 17,485 and the dead neutral Nexus slot 3,171 free before 17,528. The first command to a foreign unit is at 18,030.
- 164043: no subset of the Interceptor creations and deaths between 50,185 and 50,944 reproduces SC:R's slots, so p0's own production also differs there.

### D. Air-unit damage drift in long 1v1 games (5 games)

Signature: with `-hp`, the first difference is a few hit points on air units in a fight: Mutalisk (65 vs 62, 120 vs 118), Scourge (23 vs 25), Dropship (140 vs 135), Wraith (99 vs 98). After that the RNG drifts and Zerg larvae move differently. Ladder and ShieldBattery, 12,000-36,000 frames.

| Replay | Matchup | First HP difference | Ours / oracle misses |
|---|---|---|---|
| SB-1v1-KnockOut_1.4-1794409952 | ZvT | 20,236, Mutalisks hp 65 vs 62 | 629 / 8 |
| MM-56822E2C-B9AC-11F1-B3A2-FA167B99164A (투혼 1.4) | ZvT | 12,048, Scourge 23 vs 25 | 808 / 3 |
| MM-238EB1C0-CD57-11F1-870C-FA167B68618F (Attitude) | TvT | 21,772, Dropship 140 vs 135 | 668 / 20 |
| SB-1v1-Aiolos_1.1b-1794674482 | TvT | 35,872, Wraith 99 vs 98 | 31 / 9 |
| MM-FF95F47A-8DF2-11F1-866E-FA167B5461B6 (Aiolos) | ZvT | 12,552, Mutalisks 120 vs 118 | 16 / 0 |

Hypothesis (unverified): air damage with splash or bounce: Valkyrie Halo Rockets, Mutalisk Glave Wurm bounce targets, or Missile Turret hits. Compare the bullets around the first HP difference (`watch -idx`).

### E. ShieldBattery 2v2 start locations (4 games, from frame 10)

Signature: from frame 10-13 every selection holds units of other players (Terran SCVs selected by a Protoss player). Both engines. All 3 Anaconda 1.2 games and the 1 Nostalgic 0.99 game in the set. The other 2v2 maps (Fighting Spirit, Neo Luna, Polypoid, Python, Othello and more, 46 games) are fine.

Examples: SB-2v2-Anaconda_1.2-1794525371 (341 misses from frame 13), SB-2v2-Anaconda_1.2-1794586731, SB-2v2-Anaconda_1.2-1794587835, SB-2v2-Nostalgic_0.99-1794526815.

Hypothesis: start location assignment for Top vs Bottom on these maps (more start locations than players, or the map's force layout). ShieldBattery assigns them differently from the BW rule both engines use. Compare the frame-0 start positions with the players' first clicks (`teamprobe -to 20`).

### F. Unit pool capped at 1,700 (4 games)

Signature: late in very long 8-player games (33,000-44,000 frames), the oracle has a unit at an index our 1,700-unit array cannot hold (shows as a type difference at index 0). In 211142 our unit pool is full (1,700) from about frame 44,000. SC:R's `LMTS` unit limit is 3,400.

Examples: 211142,(8)Big Game Hunters (div 43,276; ours 913 misses, oracle 16), 221711,(8)Big Game Hunters (39,880; 1,419 vs 18), 221149,(0)Big Game Hunters (35,860; 2,479 vs 32), 221532,(8)Big Game Hunters (33,436).

Hypothesis: proven by the pool stats. Fix: a 3,400-unit array when `LMTS` says so, with the SC:R index mapping (`downgrade` maps 1.21 indexes 1,701-3,400 to 1-1,700 today, and drops the rest).

### G. Go engine crashes (2 games)

- `SB-1v1-Odyssey_2.0-1793745042` (ZvT): `attempt to get tile index for invalid position 3587 3496` at frame 14,966. bwsim plays it to the end (27,825).
- `old/protoss/snow/snow pvz4` (own, Transistor 1.2, PvZ): `index out of range [1] with length 1` in the pathfinder, after frame 11,700: `bwgame/movement.go:838` from `pathfinder.go:688`, `movement.go:1494`.

### H. Control groups 10 and higher (1 game)

`222323,(8)Big Game Hunters` desyncs from frame 811 (3,974 misses, oracle 36). At frame 43 player 4 selects control group 17 (Hotkey Select, group 0x11). Our engine rejects groups above 10 (`readActionControlGroup`), so the next right-click moves the wrong Probes; bwsim follows SC:R from frame 48. 9 games of the sample have such groups. Hypothesis: SC:R accepts more control groups (or encodes something else in that byte). Check the group range in SC:R.

### I. Oracle wrong: Top vs Bottom team games (94 games)

bwsim fails the tag test in 52 of 57 own and 42 of 50 ShieldBattery Top vs Bottom team games, at the first army contact (frames 3,000-6,000), while ours passes. bwsim does not ally Top vs Bottom teams at game start (our root cause 3). Its comparison is meaningless for these games. Not an engine task.

## Not clusters

- Ladder `oracle-wrong` (3) and `diverge-both-pass` (1): bwsim fails or both differ without a tag failure. MM-BC336864 (Attitude ZvP), MM-54630AAE (Attitude PvT), MM-C48C4E34 (투혼 TvT).
- `SB-1v1-Pole_Star_1.1-1794322984` (TvT): both fail from 17,049-18,778, SCVs near (3852,216). Probably Pole Star doors (root cause 2), handled differently by the two engines.

## Tool

```
go build -o /tmp/sweep ./tools/desync/sweep
OPENBW_DATA=testdata/bwdata /tmp/sweep -oracle-wasm bwsim.wasm -oracle-data sim.pack.gz \
  [-hp] [-list pool<TAB>path.tsv | -pool p replay.rep...] -out rows.jsonl
python3 tools/desync/sweep/summary.py rows.jsonl -v
```

Needs Node. Uses every CPU and reruns skip rows already in `-out`. 1,096 games took 43 minutes on 16 cores, most of it the 8-player games of 50,000-90,000 frames (5-10 minutes each). 500 ladder games take about 5 minutes. `tools/desync/tagmiss` prints each failing selection with the unit our engine has in that slot. `gotags -grace 12` does not count a tag whose unit died at most 12 frames before the command (command latency, see C); without it, long team games with high latency reach 20 misses while in sync.
