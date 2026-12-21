// Package statecodec saves a graph of plain Go values reachable from one root pointer as bytes, and rebuilds an
// equal graph from them in fresh memory. Pointers keep pointing where they pointed: into the same objects, the
// same slice elements, the same fields. Pointers into memory outside the graph (game data loaded separately)
// are saved by position within an External, so they can point into an equal External in another process.
//
// The graph may hold structs, arrays, slices, pointers, strings and maps of pointer-free keys and values.
// Funcs, interfaces and channels must be nil. Memory blocks are numbered in the order a depth-first walk from
// the root meets them, never by address, so equal graphs give equal bytes.
package statecodec

import (
	"bytes"
	"compress/flate"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/fnv"
	"io"
	"reflect"
	"slices"
	"sort"
	"sync"
	"unsafe"
)

var ErrUnsupported = errors.New("statecodec: unsupported value")

const (
	tagNone     = uint64(0)
	tagInternal = uint64(1) << 61
	tagExternal = uint64(2) << 61
	tagString   = uint64(3) << 61
	tagEmpty    = uint64(4) << 61
	tagMap      = uint64(5) << 61
	tagMask     = uint64(7) << 61
	idShift     = 32
	offsetMask  = uint64(1)<<idShift - 1
)

var zeroBase [0]byte

type region struct {
	start unsafe.Pointer
	lo    uintptr
	hi    uintptr
	elem  reflect.Type
	n     int
	seq   int
	id    int
}

type regions struct {
	byAddr []*region
	byID   []*region
}

func (rs *regions) find(p unsafe.Pointer) *region {
	a := uintptr(p)
	i := sort.Search(len(rs.byAddr), func(i int) bool { return rs.byAddr[i].hi > a })
	if i < len(rs.byAddr) && rs.byAddr[i].lo <= a {
		return rs.byAddr[i]
	}
	return nil
}

type unsupported string

type walker struct {
	seen      map[walkKey]bool
	all       []*region
	external  *regions
	allowMaps bool
	maps      []reflect.Value
}

type walkKey struct {
	p unsafe.Pointer
	t reflect.Type
	n int
}

func (w *walker) add(p unsafe.Pointer, elem reflect.Type, n int) {
	k := walkKey{p, elem, n}
	if w.seen[k] {
		return
	}
	w.seen[k] = true
	if w.external != nil && w.external.find(p) != nil {
		return
	}
	size := elem.Size() * uintptr(n)
	w.all = append(w.all, &region{start: p, lo: uintptr(p), hi: uintptr(p) + size, elem: elem, n: n, seq: len(w.all)})
	if hasPointers(elem) {
		for i := range n {
			w.walk(unsafe.Add(p, uintptr(i)*elem.Size()), elem)
		}
	}
}

type sliceHeader struct {
	data unsafe.Pointer
	len  int
	cap  int
}

func (w *walker) walk(p unsafe.Pointer, t reflect.Type) {
	switch t.Kind() {
	case reflect.Pointer:
		if q := *(*unsafe.Pointer)(p); q != nil && t.Elem().Size() > 0 {
			w.add(q, t.Elem(), 1)
		}
	case reflect.Slice:
		if h := (*sliceHeader)(p); h.data != nil && h.cap > 0 && t.Elem().Size() > 0 {
			w.add(h.data, t.Elem(), h.cap)
		}
	case reflect.Array:
		if hasPointers(t.Elem()) {
			for i := range t.Len() {
				w.walk(unsafe.Add(p, uintptr(i)*t.Elem().Size()), t.Elem())
			}
		}
	case reflect.Struct:
		for i := range t.NumField() {
			if f := t.Field(i); hasPointers(f.Type) {
				w.walk(unsafe.Add(p, f.Offset), f.Type)
			}
		}
	case reflect.Map:
		if *(*unsafe.Pointer)(p) == nil {
			return
		}
		m := reflect.NewAt(t, p).Elem()
		if w.allowMaps {
			for _, k := range sortedKeys(m) {
				if v := m.MapIndex(k); v.Kind() == reflect.Pointer && !v.IsNil() && v.Type().Elem().Size() > 0 {
					w.add(v.UnsafePointer(), v.Type().Elem(), 1)
				}
			}
			return
		}
		if hasPointers(t.Key()) || hasPointers(t.Elem()) {
			panic(unsupported(fmt.Sprintf("map with pointers %v", t)))
		}
		w.maps = append(w.maps, m)
	case reflect.Func, reflect.Interface, reflect.Chan, reflect.UnsafePointer:
		if *(*unsafe.Pointer)(p) != nil {
			panic(unsupported(fmt.Sprintf("non-nil %v", t)))
		}
	}
}

func (w *walker) finish() *regions {
	sort.Slice(w.all, func(i, j int) bool {
		a, b := w.all[i], w.all[j]
		if a.lo != b.lo {
			return a.lo < b.lo
		}
		return a.hi > b.hi
	})
	rs := &regions{}
	var cur *region
	for _, r := range w.all {
		if cur != nil && r.lo < cur.hi {
			if r.hi > cur.hi {
				panic(unsupported(fmt.Sprintf("%v overlaps the end of %v", r.elem, cur.elem)))
			}
			cur.seq = min(cur.seq, r.seq)
			continue
		}
		cur = r
		rs.byAddr = append(rs.byAddr, r)
	}
	rs.byID = slices.Clone(rs.byAddr)
	sort.Slice(rs.byID, func(i, j int) bool { return rs.byID[i].seq < rs.byID[j].seq })
	for i, r := range rs.byID {
		r.id = i
	}
	return rs
}

func sortedKeys(m reflect.Value) []reflect.Value {
	keys := m.MapKeys()
	sort.Slice(keys, func(i, j int) bool { return bytes.Compare(valueBytes(keys[i]), valueBytes(keys[j])) < 0 })
	return keys
}

func valueBytes(v reflect.Value) []byte {
	c := reflect.New(v.Type())
	c.Elem().Set(v)
	return bytes.Clone(unsafe.Slice((*byte)(c.UnsafePointer()), v.Type().Size()))
}

func recoverUnsupported(err *error) {
	if r := recover(); r != nil {
		if u, ok := r.(unsupported); ok {
			*err = fmt.Errorf("%w: %s", ErrUnsupported, string(u))
			return
		}
		panic(r)
	}
}

// External is memory a graph may point into but does not own, numbered by a walk from its roots.
type External struct {
	rs *regions
}

// NewExternal walks the roots, which must be non-nil pointers. Maps are walked in key order, so equal roots
// loaded in another process number their memory the same way.
func NewExternal(roots ...any) (ext *External, err error) {
	defer recoverUnsupported(&err)
	w := &walker{seen: map[walkKey]bool{}, allowMaps: true}
	for _, r := range roots {
		v := reflect.ValueOf(r)
		if v.Kind() != reflect.Pointer || v.IsNil() {
			return nil, fmt.Errorf("%w: external root %T", ErrUnsupported, r)
		}
		w.add(v.UnsafePointer(), v.Type().Elem(), 1)
	}
	return &External{rs: w.finish()}, nil
}

var hasPointersCache sync.Map

func hasPointers(t reflect.Type) bool {
	if v, ok := hasPointersCache.Load(t); ok {
		return v.(bool)
	}
	var r bool
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface, reflect.Func, reflect.Chan, reflect.UnsafePointer, reflect.String:
		r = true
	case reflect.Array:
		r = t.Len() > 0 && hasPointers(t.Elem())
	case reflect.Struct:
		for i := range t.NumField() {
			if hasPointers(t.Field(i).Type) {
				r = true
				break
			}
		}
	}
	hasPointersCache.Store(t, r)
	return r
}

func eachSlot(t reflect.Type, off uintptr, fn func(off uintptr, t reflect.Type)) {
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.String, reflect.Map, reflect.Func, reflect.Interface, reflect.Chan, reflect.UnsafePointer:
		fn(off, t)
	case reflect.Array:
		if hasPointers(t.Elem()) {
			for i := range t.Len() {
				eachSlot(t.Elem(), off+uintptr(i)*t.Elem().Size(), fn)
			}
		}
	case reflect.Struct:
		for i := range t.NumField() {
			if f := t.Field(i); hasPointers(f.Type) {
				eachSlot(f.Type, off+f.Offset, fn)
			}
		}
	}
}

var paddingCache sync.Map

// padding is the byte ranges of t no field covers. They hold whatever was in memory before, so they are
// zeroed to make equal values encode equally.
func padding(t reflect.Type) [][2]uintptr {
	if v, ok := paddingCache.Load(t); ok {
		return v.([][2]uintptr)
	}
	covered := make([]bool, t.Size())
	var mark func(t reflect.Type, off uintptr)
	mark = func(t reflect.Type, off uintptr) {
		switch t.Kind() {
		case reflect.Struct:
			for i := range t.NumField() {
				f := t.Field(i)
				mark(f.Type, off+f.Offset)
			}
		case reflect.Array:
			for i := range t.Len() {
				mark(t.Elem(), off+uintptr(i)*t.Elem().Size())
			}
		default:
			for b := off; b < off+t.Size(); b++ {
				covered[b] = true
			}
		}
	}
	mark(t, 0)
	var out [][2]uintptr
	for b := uintptr(0); b < t.Size(); b++ {
		if covered[b] {
			continue
		}
		start := b
		for b < t.Size() && !covered[b] {
			b++
		}
		out = append(out, [2]uintptr{start, b})
	}
	paddingCache.Store(t, out)
	return out
}

// LayoutHash fingerprints the memory layout of every type reachable from the given ones: names, sizes,
// field offsets. Saved bytes only decode into types with the same fingerprint.
func LayoutHash(types ...reflect.Type) uint64 {
	h := fnv.New64a()
	seen := map[reflect.Type]bool{}
	var visit func(t reflect.Type)
	visit = func(t reflect.Type) {
		fmt.Fprintf(h, "%s/%d/%d/%d;", t.String(), t.Kind(), t.Size(), t.Align())
		if seen[t] {
			return
		}
		seen[t] = true
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice:
			visit(t.Elem())
		case reflect.Array:
			fmt.Fprintf(h, "len%d;", t.Len())
			visit(t.Elem())
		case reflect.Map:
			visit(t.Key())
			visit(t.Elem())
		case reflect.Struct:
			for i := range t.NumField() {
				f := t.Field(i)
				fmt.Fprintf(h, "%s@%d:", f.Name, f.Offset)
				visit(f.Type)
			}
		}
	}
	for _, t := range types {
		visit(t)
	}
	return h.Sum64()
}

func typeKey(t reflect.Type) uint64 { return LayoutHash(t) }

func reachableTypes(root reflect.Type) map[uint64]reflect.Type {
	out := map[uint64]reflect.Type{}
	seen := map[reflect.Type]bool{}
	var visit func(t reflect.Type)
	visit = func(t reflect.Type) {
		if seen[t] {
			return
		}
		seen[t] = true
		out[typeKey(t)] = t
		switch t.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Array:
			visit(t.Elem())
		case reflect.Map:
			visit(t.Key())
			visit(t.Elem())
		case reflect.Struct:
			for i := range t.NumField() {
				visit(t.Field(i).Type)
			}
		}
	}
	visit(root)
	return out
}

// Encode saves the graph reachable from root, a non-nil pointer to a struct. Pointers into ext are saved by
// position; any other pointer must stay inside the graph.
func Encode(root any, ext *External) (out []byte, err error) {
	defer recoverUnsupported(&err)
	rv := reflect.ValueOf(root)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return nil, fmt.Errorf("%w: root %T", ErrUnsupported, root)
	}
	w := &walker{seen: map[walkKey]bool{}, external: ext.rs}
	w.add(rv.UnsafePointer(), rv.Type().Elem(), 1)
	rs := w.finish()

	var typeIDs []uint64
	typeIndex := map[reflect.Type]int{}
	typeOf := func(t reflect.Type) int {
		if i, ok := typeIndex[t]; ok {
			return i
		}
		typeIndex[t] = len(typeIDs)
		typeIDs = append(typeIDs, typeKey(t))
		return len(typeIDs) - 1
	}
	var strs []string
	strIndex := map[string]int{}
	mapIndex := map[unsafe.Pointer]int{}
	for i, m := range w.maps {
		mapIndex[m.UnsafePointer()] = i
	}

	var body bytes.Buffer
	regionTable := make([][2]int, len(rs.byID))
	for _, r := range rs.byID {
		regionTable[r.id] = [2]int{typeOf(r.elem), r.n}
		buf := bytes.Clone(unsafe.Slice((*byte)(r.start), r.hi-r.lo))
		if pad := padding(r.elem); len(pad) > 0 {
			es := r.elem.Size()
			for i := range r.n {
				for _, p := range pad {
					clear(buf[uintptr(i)*es+p[0] : uintptr(i)*es+p[1]])
				}
			}
		}
		if hasPointers(r.elem) {
			es := r.elem.Size()
			for i := range r.n {
				eachSlot(r.elem, uintptr(i)*es, func(off uintptr, t reflect.Type) {
					word := (*unsafe.Pointer)(unsafe.Pointer(&buf[off]))
					v := *word
					var stable uint64
					switch {
					case v == nil:
					case t.Kind() == reflect.String:
						s := unsafe.String((*byte)(v), *(*int)(unsafe.Pointer(&buf[off+unsafe.Sizeof(uintptr(0))])))
						idx, ok := strIndex[s]
						if !ok {
							idx = len(strs)
							strIndex[s] = idx
							strs = append(strs, s)
						}
						stable = tagString | uint64(idx)
					case t.Kind() == reflect.Map:
						stable = tagMap | uint64(mapIndex[v])
					case t.Kind() == reflect.Slice && (*sliceHeader)(unsafe.Pointer(&buf[off])).cap == 0,
						t.Kind() != reflect.Slice && t.Elem().Size() == 0:
						stable = tagEmpty
					default:
						if in := rs.find(v); in != nil {
							stable = tagInternal | uint64(in.id)<<idShift | uint64(uintptr(v)-in.lo)
						} else if ex := ext.rs.find(v); ex != nil {
							stable = tagExternal | uint64(ex.id)<<idShift | uint64(uintptr(v)-ex.lo)
						} else {
							panic(unsupported(fmt.Sprintf("%v points outside the graph", t)))
						}
					}
					*(*uint64)(unsafe.Pointer(word)) = stable
				})
			}
		}
		body.Write(buf)
	}

	rootRegion := rs.find(rv.UnsafePointer())
	var raw bytes.Buffer
	put := func(v uint64) { raw.Write(binary.AppendUvarint(nil, v)) }
	put(uint64(len(typeIDs)))
	for _, id := range typeIDs {
		_ = binary.Write(&raw, binary.LittleEndian, id)
	}
	put(uint64(len(regionTable)))
	for _, r := range regionTable {
		put(uint64(r[0]))
		put(uint64(r[1]))
	}
	put(uint64(rootRegion.id))
	put(uint64(rv.Pointer() - rootRegion.lo))
	put(uint64(len(strs)))
	for _, s := range strs {
		put(uint64(len(s)))
		raw.WriteString(s)
	}
	put(uint64(len(w.maps)))
	for _, m := range w.maps {
		_ = binary.Write(&raw, binary.LittleEndian, typeKey(m.Type()))
		keys := sortedKeys(m)
		put(uint64(len(keys)))
		for _, k := range keys {
			raw.Write(valueBytes(k))
			raw.Write(valueBytes(m.MapIndex(k)))
		}
	}
	put(uint64(body.Len()))
	raw.Write(body.Bytes())

	var z bytes.Buffer
	fw, _ := flate.NewWriter(&z, flate.DefaultCompression)
	if _, err := fw.Write(raw.Bytes()); err != nil {
		return nil, err
	}
	if err := fw.Close(); err != nil {
		return nil, err
	}
	return z.Bytes(), nil
}

var errCorrupt = errors.New("statecodec: corrupt data")

// Decode rebuilds a graph Encode saved and returns its root, a pointer to rootType. ext must be equal to the
// External the graph was saved against; rootType must be the type the root pointed to.
func Decode(data []byte, rootType reflect.Type, ext *External) (root any, err error) {
	defer func() {
		if r := recover(); r != nil {
			if u, ok := r.(unsupported); ok {
				err = fmt.Errorf("%w: %s", errCorrupt, string(u))
				return
			}
			panic(r)
		}
	}()
	raw, err := io.ReadAll(flate.NewReader(bytes.NewReader(data)))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", errCorrupt, err)
	}
	r := bytes.NewReader(raw)
	get := func() int {
		v, err := binary.ReadUvarint(r)
		if err != nil || v > uint64(len(raw)) {
			panic(unsupported("truncated"))
		}
		return int(v)
	}
	known := reachableTypes(rootType)
	types := make([]reflect.Type, get())
	for i := range types {
		var id uint64
		if err := binary.Read(r, binary.LittleEndian, &id); err != nil {
			panic(unsupported("truncated type table"))
		}
		t, ok := known[id]
		if !ok {
			panic(unsupported("unknown type"))
		}
		types[i] = t
	}
	type decodedRegion struct {
		t    reflect.Type
		n    int
		base unsafe.Pointer
		off  int
	}
	regs := make([]decodedRegion, get())
	for i := range regs {
		ti, n := get(), get()
		if ti >= len(types) {
			panic(unsupported("bad type index"))
		}
		regs[i] = decodedRegion{t: types[ti], n: n}
	}
	rootID, rootOff := get(), get()
	strs := make([]string, get())
	for i := range strs {
		b := make([]byte, get())
		if _, err := io.ReadFull(r, b); err != nil {
			panic(unsupported("truncated string"))
		}
		strs[i] = string(b)
	}
	maps := make([]reflect.Value, get())
	for i := range maps {
		var id uint64
		if err := binary.Read(r, binary.LittleEndian, &id); err != nil {
			panic(unsupported("truncated map"))
		}
		mt, ok := known[id]
		if !ok || mt.Kind() != reflect.Map {
			panic(unsupported("unknown map type"))
		}
		n := get()
		m := reflect.MakeMapWithSize(mt, n)
		for range n {
			k, v := reflect.New(mt.Key()), reflect.New(mt.Elem())
			if _, err := io.ReadFull(r, unsafe.Slice((*byte)(k.UnsafePointer()), mt.Key().Size())); err != nil {
				panic(unsupported("truncated map entry"))
			}
			if _, err := io.ReadFull(r, unsafe.Slice((*byte)(v.UnsafePointer()), mt.Elem().Size())); err != nil {
				panic(unsupported("truncated map entry"))
			}
			m.SetMapIndex(k.Elem(), v.Elem())
		}
		maps[i] = m
	}
	bodyLen := get()
	body := raw[len(raw)-r.Len():]
	if len(body) != bodyLen {
		panic(unsupported("body length"))
	}

	keep := make([]reflect.Value, len(regs))
	off := 0
	for i := range regs {
		reg := &regs[i]
		v := reflect.New(reflect.ArrayOf(reg.n, reg.t))
		keep[i] = v
		reg.base = v.UnsafePointer()
		reg.off = off
		off += int(reg.t.Size()) * reg.n
	}
	if off != len(body) || rootID >= len(regs) {
		panic(unsupported("region table does not match body"))
	}
	extRegions := ext.rs.byID
	for _, reg := range regs {
		size := int(reg.t.Size()) * reg.n
		src := body[reg.off : reg.off+size]
		scratch := bytes.Clone(src)
		var slots []uintptr
		var kinds []reflect.Type
		if hasPointers(reg.t) {
			for j := range reg.n {
				eachSlot(reg.t, uintptr(j)*reg.t.Size(), func(o uintptr, t reflect.Type) {
					slots = append(slots, o)
					kinds = append(kinds, t)
					*(*uint64)(unsafe.Pointer(&scratch[o])) = 0
				})
			}
		}
		copy(unsafe.Slice((*byte)(reg.base), size), scratch)
		for si, o := range slots {
			v := binary.LittleEndian.Uint64(src[o:])
			addr := unsafe.Add(reg.base, o)
			payload := v &^ tagMask
			id, at := int(payload>>idShift), uintptr(payload&offsetMask)
			switch v & tagMask {
			case tagNone:
			case tagString:
				if int(payload) >= len(strs) {
					panic(unsupported("bad string index"))
				}
				*(*string)(addr) = strs[payload]
			case tagMap:
				if int(payload) >= len(maps) {
					panic(unsupported("bad map index"))
				}
				reflect.NewAt(kinds[si], addr).Elem().Set(maps[payload])
			case tagEmpty:
				*(*unsafe.Pointer)(addr) = unsafe.Pointer(&zeroBase)
			case tagInternal:
				if id >= len(regs) || at >= reg0Size(regs[id].t, regs[id].n) {
					panic(unsupported("bad internal pointer"))
				}
				*(*unsafe.Pointer)(addr) = unsafe.Add(regs[id].base, at)
			case tagExternal:
				if id >= len(extRegions) || at >= extRegions[id].hi-extRegions[id].lo {
					panic(unsupported("bad external pointer"))
				}
				*(*unsafe.Pointer)(addr) = unsafe.Add(extRegions[id].start, at)
			default:
				panic(unsupported("bad tag"))
			}
		}
	}
	if regs[rootID].t != rootType || uintptr(rootOff) >= reg0Size(regs[rootID].t, regs[rootID].n) {
		panic(unsupported("root type"))
	}
	return reflect.NewAt(rootType, unsafe.Add(regs[rootID].base, rootOff)).Interface(), nil
}

func reg0Size(t reflect.Type, n int) uintptr { return t.Size() * uintptr(n) }
