package store

import "strings"

// A ref is base32 of 16 generation bits and 34 sequence bits; Add keeps buffered seqs within 2^34, so refs are unique.
const (
	refLen      = 10
	refSeqBits  = 34
	refSeqMask  = 1<<refSeqBits - 1
	refGenMask  = 1<<16 - 1
	refAlphabet = "0123456789abcdefghjkmnpqrstvwxyz" // Crockford base32, lower case
)

func encodeRef(gen, seq uint64) string {
	v := (gen&refGenMask)<<refSeqBits | seq&refSeqMask
	var b [refLen]byte
	for i := refLen - 1; i >= 0; i-- {
		b[i] = refAlphabet[v&31]
		v >>= 5
	}
	return string(b[:])
}

// decodeRef returns the generation and sequence bits of ref, or ok false when ref is not in ref form.
func decodeRef(ref string) (gen, seq uint64, ok bool) {
	if len(ref) != refLen {
		return 0, 0, false
	}
	var v uint64
	for i := range refLen {
		d := strings.IndexByte(refAlphabet, lower(ref[i]))
		if d < 0 {
			return 0, 0, false
		}
		v = v<<5 | uint64(d)
	}
	return v >> refSeqBits, v & refSeqMask, true
}

func lower(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}
