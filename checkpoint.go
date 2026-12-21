package openbw

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"reflect"

	"github.com/marianogappa/openbw-go/bwgame"
	"github.com/marianogappa/openbw-go/internal/statecodec"
)

// ErrCheckpointMismatch is returned by Resume for a checkpoint of another replay, game data, rules or
// openbw-go build, or one made without the command tracking the resumed game wants.
var ErrCheckpointMismatch = errors.New("openbw: checkpoint does not match")

// ErrNotCheckpointable is returned by Checkpoint while a frame is half processed or events are still buffered.
var ErrNotCheckpointable = errors.New("openbw: no checkpoint possible now")

const checkpointMagic = "OBWCKPT1"

type checkpointRoot struct {
	St      *bwgame.State
	Actions *bwgame.ActionState
	Replay  *bwgame.ReplayState
	Cmd     *commandTracker
	Kills   map[UnitID]killerInfo
	Seq     int64
}

var checkpointLayout = statecodec.LayoutHash(
	reflect.TypeOf(checkpointRoot{}),
	reflect.TypeOf(bwgame.GlobalState{}),
	reflect.TypeOf(bwgame.GameState{}),
)

type checkpointHeader struct {
	Layout    uint64
	DataHash  [32]byte
	Replay    [32]byte
	Rules     uint64
	Frame     int32
	StateHash uint64
}

// Checkpoint saves the game so that Resume can continue it from this frame, giving the same events and state
// as playing on. It works between frames once every buffered event was taken: from Events, in the loop body
// of the last event of a frame (a Tick is always last), or after AdvanceTo with Kinds: NoKinds.
// The checkpoint holds neither the game data nor the replay, which Resume needs again.
func (g *Game) Checkpoint() ([]byte, error) {
	if g.err != nil || !g.commandsNext || g.head != len(g.buf) || g.cmd != nil && g.cmd.current != nil {
		return nil, ErrNotCheckpointable
	}
	ext, err := statecodec.NewExternal(g.st.Global, g.st.Game)
	if err != nil {
		return nil, fmt.Errorf("openbw: checkpoint: %w", err)
	}
	replaySt := *g.funcs.ReplayState()
	replaySt.ActionsDataBuffer = nil
	body, err := statecodec.Encode(&checkpointRoot{
		St:      g.st,
		Actions: g.funcs.ActionState(),
		Replay:  &replaySt,
		Cmd:     g.cmd,
		Kills:   g.containerKills,
		Seq:     g.seq,
	}, ext)
	if err != nil {
		return nil, fmt.Errorf("openbw: checkpoint: %w", err)
	}
	h := checkpointHeader{
		Layout:    checkpointLayout,
		DataHash:  g.dataHash(),
		Replay:    sha256.Sum256(g.prepared.Loadable),
		Rules:     rulesHash(g.st.Game.Rules),
		Frame:     g.st.CurrentFrame,
		StateHash: bwgame.StateHash(g.st),
	}
	var out bytes.Buffer
	out.WriteString(checkpointMagic)
	if err := binary.Write(&out, binary.LittleEndian, h); err != nil {
		return nil, err
	}
	out.Write(body)
	return out.Bytes(), nil
}

// CheckpointFrame is the frame a checkpoint was made at, or an error for bytes that are not a checkpoint.
func CheckpointFrame(checkpoint []byte) (int32, error) {
	h, _, err := readCheckpointHeader(checkpoint)
	return h.Frame, err
}

// Resume opens replay like Open and continues it from a checkpoint Checkpoint made of the same replay with
// the same game data and rules. Events then start with those of the frame after the checkpoint.
// opts may ask for other Kinds, Classes, TickEvery or MaxFrame than the game that made the checkpoint, except
// that KindCommandResult needs a checkpoint of a game that had it.
func Resume(replay []byte, opts Options, checkpoint []byte) (*Game, error) {
	h, body, err := readCheckpointHeader(checkpoint)
	if err != nil {
		return nil, err
	}
	if h.Layout != checkpointLayout {
		return nil, fmt.Errorf("%w: made by another openbw-go build", ErrCheckpointMismatch)
	}
	g, err := Open(replay, opts)
	if err != nil {
		return nil, err
	}
	switch {
	case h.Replay != sha256.Sum256(g.prepared.Loadable):
		return nil, fmt.Errorf("%w: another replay", ErrCheckpointMismatch)
	case h.DataHash != g.dataHash():
		return nil, fmt.Errorf("%w: other game data", ErrCheckpointMismatch)
	case h.Rules != rulesHash(g.st.Game.Rules):
		return nil, fmt.Errorf("%w: other rules", ErrCheckpointMismatch)
	}
	ext, err := statecodec.NewExternal(g.st.Global, g.st.Game)
	if err != nil {
		return nil, fmt.Errorf("openbw: resume: %w", err)
	}
	v, err := statecodec.Decode(body, reflect.TypeOf(checkpointRoot{}), ext)
	if err != nil {
		return nil, fmt.Errorf("openbw: resume: %w", err)
	}
	root := v.(*checkpointRoot)
	if g.cmd != nil && root.Cmd == nil {
		return nil, fmt.Errorf("%w: made without KindCommandResult", ErrCheckpointMismatch)
	}
	root.Replay.ActionsDataBuffer = g.funcs.ReplayState().ActionsDataBuffer
	g.st = root.St
	g.funcs = bwgame.NewReplayFunctions(root.St, root.Actions, root.Replay)
	var hooks bwgame.Hooks
	if opts.Engine != nil {
		hooks = opts.Engine.Hooks
	}
	g.cmd = nil
	g.install(hooks)
	if g.cmd != nil {
		*g.cmd = *root.Cmd
	}
	g.containerKills = root.Kills
	if g.containerKills == nil {
		g.containerKills = map[UnitID]killerInfo{}
	}
	g.seq = root.Seq
	g.buf, g.head = nil, 0
	g.commandsNext = true
	if g.st.CurrentFrame != h.Frame || bwgame.StateHash(g.st) != h.StateHash {
		return nil, fmt.Errorf("openbw: resume: state differs from the checkpoint's")
	}
	return g, nil
}

func readCheckpointHeader(b []byte) (checkpointHeader, []byte, error) {
	var h checkpointHeader
	n := len(checkpointMagic) + binary.Size(h)
	if len(b) < n || string(b[:len(checkpointMagic)]) != checkpointMagic {
		return h, nil, fmt.Errorf("%w: not a checkpoint", ErrCheckpointMismatch)
	}
	if err := binary.Read(bytes.NewReader(b[len(checkpointMagic):n]), binary.LittleEndian, &h); err != nil {
		return h, nil, err
	}
	return h, b[n:], nil
}

func (g *Game) dataHash() [32]byte {
	return sha256.Sum256([]byte(g.data.FilesHash()))
}

func rulesHash(r bwgame.Rules) uint64 {
	h := fnv.New64a()
	fmt.Fprintf(h, "%#v", r)
	return h.Sum64()
}
