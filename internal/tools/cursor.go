package tools

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"time"
)

// cursorVersion is the first byte of every cursor; bump it when the layout changes.
const cursorVersion = 1

var (
	errCursorGeneration = errors.New("cursor: issued by another kernelward instance or before a restart; " +
		"repeat the call without cursor")
	errCursorFilters = errors.New("cursor: issued for different filters; repeat the original filters or omit cursor")
)

// cursor pins page one's store, filters, snapshot (maxSeq) and window, and the order key of the last row shown.
type cursor struct {
	gen, hash uint64
	maxSeq    uint64
	window    Window
	last      time.Time
	seq       uint64
}

// filterHash returns the FNV-1a hash of args as canonical JSON, ignoring paging and rendering arguments.
func filterHash(args any) (uint64, error) {
	data, err := json.Marshal(args)
	if err != nil {
		return 0, fmt.Errorf("encode arguments: %w", err)
	}
	fields := map[string]any{}
	if err := json.Unmarshal(data, &fields); err != nil {
		return 0, fmt.Errorf("decode arguments: %w", err)
	}
	for _, k := range []string{"cursor", "limit", "max_tokens", "format", "verbosity"} { // design D10
		delete(fields, k)
	}
	canonical, err := json.Marshal(fields) // map keys marshal sorted
	if err != nil {
		return 0, fmt.Errorf("encode canonical arguments: %w", err)
	}
	h := fnv.New64a()
	_, _ = h.Write(canonical) // hash.Hash writes never fail
	return h.Sum64(), nil
}

// encode returns the cursor as base64url of a version byte, two fixed 64-bit words and varints.
func (c cursor) encode() string {
	b := []byte{cursorVersion}
	b = binary.BigEndian.AppendUint64(b, c.gen)
	b = binary.BigEndian.AppendUint64(b, c.hash)
	b = binary.AppendUvarint(b, c.maxSeq)
	b = binary.AppendUvarint(b, c.seq)
	for _, t := range []time.Time{c.window.From, c.window.To, c.last} {
		b = binary.AppendVarint(b, t.Unix())
		b = binary.AppendVarint(b, int64(t.Nanosecond()))
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

// decodeCursor parses s and checks that this store and these filter arguments issued it.
func decodeCursor(s string, gen, hash uint64) (cursor, error) {
	malformed := fmt.Errorf("cursor: %s is not a cursor from this server; use a next_cursor value, or omit cursor "+
		"to start from the first page", quote(s))
	data, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(data) < 17 || data[0] != cursorVersion {
		return cursor{}, malformed
	}
	c := cursor{gen: binary.BigEndian.Uint64(data[1:9]), hash: binary.BigEndian.Uint64(data[9:17])}
	r := bytes.NewReader(data[17:])
	if c.maxSeq, err = binary.ReadUvarint(r); err != nil {
		return cursor{}, malformed
	}
	if c.seq, err = binary.ReadUvarint(r); err != nil || c.seq == 0 {
		return cursor{}, malformed
	}
	times := make([]time.Time, 3)
	for i := range times {
		sec, err := binary.ReadVarint(r)
		if err != nil {
			return cursor{}, malformed
		}
		nsec, err := binary.ReadVarint(r)
		if err != nil || nsec < 0 || nsec >= int64(time.Second) {
			return cursor{}, malformed
		}
		times[i] = time.Unix(sec, nsec).UTC()
	}
	if r.Len() != 0 {
		return cursor{}, malformed
	}
	c.window, c.last = Window{From: times[0], To: times[1]}, times[2]
	switch {
	case c.gen != gen:
		return cursor{}, errCursorGeneration
	case c.hash != hash:
		return cursor{}, errCursorFilters
	}
	return c, nil
}
