package luogu

import "encoding/binary"

// Luogu serves application/vnd.luogu.spilopelia.contest-scoreboard. Each
// independently sized FlatBuffer starts with a four-byte big-endian length.
// Offsets inside a frame are little-endian and never refer to another frame.
type scoreFrame []byte

type scoreTable struct {
	data       scoreFrame
	base, size int
	fields     []byte
}

func (f scoreFrame) target(ref int) (int, bool) {
	if ref < 0 || ref > len(f)-4 {
		return 0, false
	}
	delta := binary.LittleEndian.Uint32(f[ref:])
	if delta < 4 || delta > uint32(len(f)-ref-4) {
		return 0, false
	}
	return ref + int(delta), true
}

// The table's displacement is signed: consecutive rows may share a vtable
// on either side of the object. Validate both spans before reading any slot.
func (f scoreFrame) table(ref, columns int) (scoreTable, bool) {
	pos, ok := f.target(ref)
	if !ok {
		return scoreTable{}, false
	}
	offset := int64(pos) - int64(int32(binary.LittleEndian.Uint32(f[pos:])))
	if offset < 4 || offset > int64(len(f)-4) {
		return scoreTable{}, false
	}
	v := int(offset)
	n := int(binary.LittleEndian.Uint16(f[v:]))
	size := int(binary.LittleEndian.Uint16(f[v+2:]))
	if n < 4 || n%2 != 0 || n > 4+2*columns || n > len(f)-v || size < 4 || size > len(f)-pos ||
		(v < pos+size && pos < v+n) {
		return scoreTable{}, false
	}
	return scoreTable{data: f, base: pos, size: size, fields: f[v+4 : v+n]}, true
}

// A defaulted scalar is absent from the buffer. Its wire value is zero.
// References marked as required by the schema must have a nonzero slot.
func (t scoreTable) field(i, width int) (int, bool) {
	if i*2 >= len(t.fields) {
		return 0, true
	}
	off := int(binary.LittleEndian.Uint16(t.fields[i*2:]))
	if off == 0 {
		return 0, true
	}
	if off < 4 || off > t.size-width {
		return 0, false
	}
	return t.base + off, true
}
func (t scoreTable) number(i int) (uint64, bool) {
	pos, ok := t.field(i, 8)
	if pos == 0 {
		return 0, ok
	}
	return binary.LittleEndian.Uint64(t.data[pos:]), true
}
func (t scoreTable) octet(i int) (byte, bool) {
	pos, ok := t.field(i, 1)
	if pos == 0 {
		return 0, ok
	}
	return t.data[pos], true
}
func (t scoreTable) vector(i, stride int) (int, int, bool) {
	pos, ok := t.field(i, 4)
	if !ok || pos == 0 {
		return 0, 0, false
	}
	off, ok := t.data.target(pos)
	if !ok {
		return 0, 0, false
	}
	n := binary.LittleEndian.Uint32(t.data[off:])
	if n > uint32((len(t.data)-off-4)/stride) {
		return 0, 0, false
	}
	return off + 4, int(n), true
}
func (f scoreFrame) problemID(ref int) (string, bool) {
	pos, ok := f.target(ref)
	if !ok {
		return "", false
	}
	n := binary.LittleEndian.Uint32(f[pos:])
	if n == 0 || n > 100 || int(n) >= len(f)-pos-4 || f[pos+4+int(n)] != 0 {
		return "", false
	}
	return string(f[pos+4 : pos+4+int(n)]), true
}

func nextScoreFrame(data []byte) (scoreFrame, []byte, error) {
	if len(data) < 4 {
		return nil, nil, invalid
	}
	size := binary.BigEndian.Uint32(data)
	if size < 8 || size > uint32(len(data)-4) {
		return nil, nil, invalid
	}
	n := 4 + int(size)
	return data[4:n], data[n:], nil
}
