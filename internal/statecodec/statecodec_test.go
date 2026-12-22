package statecodec

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
	"unsafe"
)

type node struct {
	Name  string
	Value int32
	Next  *node
	Prev  *node
	Data  *shared
	Inner *int32
}

type shared struct {
	Kind  string
	Table []int64
}

type link struct {
	Prev, Next *item
}

type item struct {
	ID   uint32
	Link link
}

type graph struct {
	Nodes   []node
	Head    *node
	Items   [][]item
	Free    *item
	Ext     *shared
	ExtElem *int64
	Empty   []int32
	Nil     []int32
	Sub     []item
	Counts  map[uint32]int32
	NilMap  map[uint32]int32
	Fixed   [3]*node
	Label   string
	Fn      func()
}

func newExternal(t *testing.T) (*shared, *External) {
	t.Helper()
	s := &shared{Kind: "global", Table: []int64{10, 20, 30}}
	ext, err := NewExternal(s)
	if err != nil {
		t.Fatal(err)
	}
	return s, ext
}

func buildGraph(s *shared) *graph {
	g := &graph{Nodes: make([]node, 4, 6), Items: [][]item{make([]item, 3), make([]item, 2)}, Label: "root"}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		n.Name = []string{"a", "b", "a", ""}[i]
		n.Value = int32(i * 7)
		n.Next = &g.Nodes[(i+1)%len(g.Nodes)]
		n.Prev = &g.Nodes[(i+len(g.Nodes)-1)%len(g.Nodes)]
		n.Data = s
	}
	g.Nodes[2].Inner = &g.Nodes[1].Value
	g.Head = &g.Nodes[1]
	g.Items[0][0].Link.Next = &g.Items[1][1]
	g.Items[1][1].Link.Prev = &g.Items[0][0]
	g.Items[0][2].ID = 99
	g.Free = &g.Items[0][2]
	g.Ext = s
	g.ExtElem = &s.Table[2]
	g.Empty = []int32{}
	g.Sub = g.Items[0][1:2]
	g.Counts = map[uint32]int32{3: 30, 1: 10, 2: 20}
	g.Fixed = [3]*node{&g.Nodes[3], nil, g.Head}
	return g
}

func TestRoundTrip(t *testing.T) {
	s, ext := newExternal(t)
	g := buildGraph(s)
	b, err := Encode(g, ext)
	if err != nil {
		t.Fatal(err)
	}
	v, err := Decode(b, reflect.TypeOf(graph{}), ext)
	if err != nil {
		t.Fatal(err)
	}
	d := v.(*graph)
	if !reflect.DeepEqual(g, d) {
		t.Fatal("decoded graph differs")
	}
	switch {
	case &d.Nodes[0] == &g.Nodes[0]:
		t.Fatal("decoded graph shares memory with the original")
	case d.Nodes[0].Next != &d.Nodes[1], d.Head != &d.Nodes[1], d.Fixed[2] != d.Head:
		t.Fatal("pointers into a slice lost their identity")
	case d.Nodes[2].Inner != &d.Nodes[1].Value:
		t.Fatal("pointer to a field lost its target")
	case d.Items[0][0].Link.Next != &d.Items[1][1], d.Free != &d.Items[0][2]:
		t.Fatal("pointers between slices lost their identity")
	case &d.Sub[0] != &d.Items[0][1], cap(d.Sub) != 2:
		t.Fatal("a subslice no longer shares its backing array")
	case d.Ext != s, d.ExtElem != &s.Table[2], d.Nodes[0].Data != s:
		t.Fatal("external pointers do not point into the external")
	case d.Empty == nil || len(d.Empty) != 0, d.Nil != nil, d.NilMap != nil:
		t.Fatal("empty and nil slices or maps were confused")
	case cap(d.Nodes) != 6:
		t.Fatal("slice capacity changed")
	}
	d.Counts[4] = 40
	if _, ok := g.Counts[4]; ok {
		t.Fatal("decoded map shares the original")
	}
}

func TestEqualGraphsEncodeEqually(t *testing.T) {
	s1, ext1 := newExternal(t)
	s2, ext2 := newExternal(t)
	a, err := Encode(buildGraph(s1), ext1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Encode(buildGraph(s2), ext2)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Fatal("equal graphs at different addresses encode differently")
	}
}

func TestDecodeAgainstAnotherExternal(t *testing.T) {
	s1, ext1 := newExternal(t)
	b, err := Encode(buildGraph(s1), ext1)
	if err != nil {
		t.Fatal(err)
	}
	s2, ext2 := newExternal(t)
	v, err := Decode(b, reflect.TypeOf(graph{}), ext2)
	if err != nil {
		t.Fatal(err)
	}
	if d := v.(*graph); d.Ext != s2 || d.ExtElem != &s2.Table[2] {
		t.Fatal("external pointers were not moved to the new external")
	}
}

func TestUnsupported(t *testing.T) {
	s, ext := newExternal(t)
	g := buildGraph(s)
	g.Fn = func() {}
	if _, err := Encode(g, ext); !errors.Is(err, ErrUnsupported) {
		t.Fatalf("func: got %v", err)
	}
	g = buildGraph(s)
	g.Head = &node{Data: &shared{}}
	stray := &shared{Kind: "stray"}
	g.Head.Data = stray
	if _, err := Encode(g, ext); err != nil {
		t.Fatalf("pointers to heap objects are part of the graph: %v", err)
	}
}

func TestCorruptData(t *testing.T) {
	s, ext := newExternal(t)
	b, err := Encode(buildGraph(s), ext)
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{nil, b[:len(b)/2], append([]byte{1}, b...)} {
		if _, err := Decode(bad, reflect.TypeOf(graph{}), ext); err == nil {
			t.Fatal("corrupt data decoded")
		}
	}
	if _, err := Decode(b, reflect.TypeOf(node{}), ext); err == nil {
		t.Fatal("decoded into the wrong root type")
	}
}

func TestLayoutHash(t *testing.T) {
	type a struct{ X, Y int32 }
	type b struct{ Y, X int32 }
	if LayoutHash(reflect.TypeOf(a{})) == LayoutHash(reflect.TypeOf(b{})) {
		t.Fatal("different layouts hash the same")
	}
	if LayoutHash(reflect.TypeOf(graph{})) != LayoutHash(reflect.TypeOf(graph{})) {
		t.Fatal("hash is not stable")
	}
}

type padded struct {
	A int8
	B int64
	C int16
}

type paddedRoot struct {
	Items []padded
}

func TestPaddingIsZeroed(t *testing.T) {
	_, ext := newExternal(t)
	a := &paddedRoot{Items: make([]padded, 2)}
	b := &paddedRoot{Items: make([]padded, 2)}
	for i := range a.Items {
		a.Items[i] = padded{1, 2, 3}
		b.Items[i] = padded{1, 2, 3}
		raw := unsafe.Slice((*byte)(unsafe.Pointer(&b.Items[i])), unsafe.Sizeof(b.Items[i]))
		raw[1], raw[20] = 0xAA, 0xBB
	}
	ea, err := Encode(a, ext)
	if err != nil {
		t.Fatal(err)
	}
	eb, err := Encode(b, ext)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(ea, eb) {
		t.Fatal("padding bytes leaked into the encoding")
	}
}
