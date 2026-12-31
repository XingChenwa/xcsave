package gta

import (
	"encoding/binary"
	"math/bits"
)

// The game uses SHA-256 resumed after fixed inner/outer blocks, rather than
// HMAC(key, message). Keep this implementation local to the ASAV codec.
var roundConstants = [...]uint32{
	0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
	0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
	0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
	0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
	0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
	0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
	0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
	0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
}
var innerState = [8]uint32{0x4710eaaa, 0x037ccc2c, 0x6f0951e4, 0xf47e5cab, 0x4336b48a, 0xd406ccbd, 0xffb06142, 0x3ab12b69}
var outerState = [8]uint32{0x249f1d72, 0x38af7fb4, 0xfb751a8b, 0x18cc9974, 0x1983ca88, 0x9600194a, 0x1f423665, 0x81b17751}

func resumedSHA(state [8]uint32, message []byte) []byte {
	fullLen := 64 + len(message)
	padding := make([]byte, 1+(56-(fullLen+1)%64+64)%64+8)
	padding[0] = 0x80
	binary.BigEndian.PutUint64(padding[len(padding)-8:], uint64(fullLen)*8)
	data := make([]byte, 0, len(message)+len(padding))
	data = append(data, message...)
	data = append(data, padding...)
	for offset := 0; offset < len(data); offset += 64 {
		var w [64]uint32
		for i := 0; i < 16; i++ {
			w[i] = binary.BigEndian.Uint32(data[offset+4*i:])
		}
		for i := 16; i < 64; i++ {
			x, y := w[i-15], w[i-2]
			s0 := bits.RotateLeft32(x, -7) ^ bits.RotateLeft32(x, -18) ^ (x >> 3)
			s1 := bits.RotateLeft32(y, -17) ^ bits.RotateLeft32(y, -19) ^ (y >> 10)
			w[i] = w[i-16] + s0 + w[i-7] + s1
		}
		a, b, c, d, e, f, g, h := state[0], state[1], state[2], state[3], state[4], state[5], state[6], state[7]
		for i := 0; i < 64; i++ {
			s1 := bits.RotateLeft32(e, -6) ^ bits.RotateLeft32(e, -11) ^ bits.RotateLeft32(e, -25)
			t1 := h + s1 + ((e & f) ^ (^e & g)) + roundConstants[i] + w[i]
			s0 := bits.RotateLeft32(a, -2) ^ bits.RotateLeft32(a, -13) ^ bits.RotateLeft32(a, -22)
			t2 := s0 + ((a & b) ^ (a & c) ^ (b & c))
			h, g, f, e, d, c, b, a = g, f, e, d+t1, c, b, a, t1+t2
		}
		for i, v := range [8]uint32{a, b, c, d, e, f, g, h} {
			state[i] += v
		}
	}
	out := make([]byte, 0, 32)
	for _, v := range state {
		out = binary.BigEndian.AppendUint32(out, v)
	}
	return out
}
func integrityTag(data []byte) []byte { return resumedSHA(outerState, resumedSHA(innerState, data)) }

func headerChecksum(header []byte) uint32 {
	x := uint32(0x4bf672ed)
	for i, c := range header[:headerSize] {
		if i >= 0x160 && i < 0x164 {
			c = 0
		}
		x += uint32(int32(int8(c)))
		x += x << 10
		x ^= x >> 6
	}
	x += x << 3
	x ^= x >> 11
	return x + (x << 15)
}
