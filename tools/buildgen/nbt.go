package main

import (
	"encoding/binary"
	"fmt"
	"math"
)

// tagReader reads NBT as Java Edition stores it.
type tagReader struct{ b []byte }

func (r *tagReader) take(n int) []byte { v := r.b[:n]; r.b = r.b[n:]; return v }
func (r *tagReader) length() int       { return int(int32(binary.BigEndian.Uint32(r.take(4)))) }
func (r *tagReader) text() string {
	return string(r.take(int(binary.BigEndian.Uint16(r.take(2)))))
}

func (r *tagReader) value(kind byte) any {
	switch kind {
	case 1:
		return int32(int8(r.take(1)[0]))
	case 2:
		return int32(int16(binary.BigEndian.Uint16(r.take(2))))
	case 3:
		return int32(binary.BigEndian.Uint32(r.take(4)))
	case 4:
		return int64(binary.BigEndian.Uint64(r.take(8)))
	case 5:
		return math.Float32frombits(binary.BigEndian.Uint32(r.take(4)))
	case 6:
		return math.Float64frombits(binary.BigEndian.Uint64(r.take(8)))
	case 7:
		return r.take(r.length())
	case 8:
		return r.text()
	case 9:
		of, n := r.take(1)[0], r.length()
		list := make([]any, 0, n)
		for range n {
			list = append(list, r.value(of))
		}
		return list
	case 10:
		m := map[string]any{}
		for {
			of := r.take(1)[0]
			if of == 0 {
				return m
			}
			name := r.text()
			m[name] = r.value(of)
		}
	case 11, 12:
		size := map[byte]int{11: 4, 12: 8}[kind]
		return r.take(r.length() * size)
	}
	panic(fmt.Sprint("unknown tag ", kind))
}

func decode(b []byte) map[string]any {
	r := tagReader{b}
	kind := r.take(1)[0]
	r.text()
	return r.value(kind).(map[string]any)
}
