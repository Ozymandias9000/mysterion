package library

import (
	"encoding/binary"
	"sort"
	"strings"
	"unsafe"
)

// The vocabulary is every distinct word of every entry once, with the entries each word occurs
// in. A query word matches an entry exactly when it is inside one of that entry's words, so
// search scans the vocabulary (small: words repeat across entries) instead of every entry's
// words, then takes the entries of the words that matched.
//
// It belongs to one generation of the full index. Entries Mysterion wrote since (the log) are
// searched through their own words instead.
//
// File: magic, gen, V (words), P (postings), then starts [V+1]uint32 into the text,
// postOff [V+1]uint32 into postings, postings [P]uint32 (record numbers in the full index),
// then the text: the words joined by "\n".

const vocabMagic = "MZVO"

type vocab struct {
	text     string
	starts   []uint32
	postOff  []uint32
	postings []uint32
}

// writeVocab builds the vocabulary of the records' words and saves it for generation gen.
func writeVocab(path string, gen int64, words []string) error {
	ids := map[string]uint32{}
	var list [][]uint32
	var order []string
	for rec, ws := range words {
		for len(ws) > 0 {
			i := strings.IndexByte(ws, '\n')
			if i < 0 {
				i = len(ws)
			}
			w := ws[:i]
			ws = ws[min(i+1, len(ws)):]
			id, ok := ids[w]
			if !ok {
				id = uint32(len(order))
				ids[w] = id
				order = append(order, w)
				list = append(list, nil)
			}
			list[id] = append(list[id], uint32(rec))
		}
	}
	p := 0
	for _, l := range list {
		p += len(l)
	}
	var b []byte
	b = append(b, vocabMagic...)
	b = binary.LittleEndian.AppendUint64(b, uint64(gen))
	b = binary.LittleEndian.AppendUint64(b, uint64(len(order)))
	b = binary.LittleEndian.AppendUint64(b, uint64(p))
	b = append(b, 0, 0, 0, 0) // pad the header to a multiple of 4 for the uint32 arrays
	at := uint32(0)
	for _, w := range order {
		b = binary.LittleEndian.AppendUint32(b, at)
		at += uint32(len(w)) + 1
	}
	b = binary.LittleEndian.AppendUint32(b, at)
	at = 0
	for _, l := range list {
		b = binary.LittleEndian.AppendUint32(b, at)
		at += uint32(len(l))
	}
	b = binary.LittleEndian.AppendUint32(b, at)
	for _, l := range list {
		for _, r := range l {
			b = binary.LittleEndian.AppendUint32(b, r)
		}
	}
	for _, w := range order {
		b = append(b, w...)
		b = append(b, '\n')
	}
	return writeAside(path, b)
}

// readVocab maps the vocabulary of generation gen, if there is one.
func readVocab(path string, gen int64) (*vocab, bool) {
	data, ok := mapFile(path, -1, false) // search touches a small part of it
	if !ok || len(data) < 32 || data[:4] != vocabMagic {
		return nil, false
	}
	u64 := func(o int) uint64 { return binary.LittleEndian.Uint64(unsafe.Slice(unsafe.StringData(data[o:]), 8)) }
	if int64(u64(4)) != gen {
		return nil, false
	}
	v, p := int(u64(12)), int(u64(20))
	need := 32 + 4*(2*(v+1)+p)
	if v < 0 || p < 0 || need > len(data) || uintptr(unsafe.Pointer(unsafe.StringData(data)))%4 != 0 {
		return nil, false
	}
	arr := func(o, n int) []uint32 {
		return unsafe.Slice((*uint32)(unsafe.Pointer(unsafe.StringData(data[o:]))), n)
	}
	x := &vocab{starts: arr(32, v+1), postOff: arr(32+4*(v+1), v+1), postings: arr(32+8*(v+1), p), text: data[need:]}
	if int(x.starts[v]) != len(x.text) || int(x.postOff[v]) != p {
		return nil, false
	}
	return x, true
}

// match marks the records with a word that contains q.
func (v *vocab) match(q string, mark func(rec uint32)) {
	t := v.text
	from := 0
	for {
		i := strings.Index(t[from:], q)
		if i < 0 {
			return
		}
		pos := uint32(from + i)
		// The word holding pos: the last start at or before it.
		w := sort.Search(len(v.starts), func(k int) bool { return v.starts[k] > pos }) - 1
		for _, r := range v.postings[v.postOff[w]:v.postOff[w+1]] {
			mark(r)
		}
		from = int(v.starts[w+1]) // next word
		if from >= len(t) {
			return
		}
	}
}
