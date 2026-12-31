package ps5format

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"encoding/binary"
	"fmt"
	"math/bits"
	"regexp"
)

// Port of the original GTA VI ASAV story container helpers used by the
// Flutter/Python reference implementations. Only the read/verify/decode side is
// required by upload verification; the encode helpers are kept for local
// fixtures and round-trip checks.
const (
	asavHeaderSize  = 0x170
	asavTagLength   = 32
	asavEncrypted   = 0x80
	asavIntegrity   = 0x100
	asavMaxJSAVSize = 64 * 1024 * 1024
)

var (
	asavKey = []byte{
		0x76, 0xa1, 0x50, 0x74, 0xd1, 0xda, 0xee, 0xa8,
		0x7a, 0x1d, 0x19, 0xef, 0xac, 0x61, 0xe8, 0xba,
		0xb3, 0xcc, 0xe5, 0xa1, 0x96, 0x58, 0xc5, 0xf5,
		0xcb, 0x99, 0x8d, 0x22, 0x61, 0x91, 0x9e, 0xb2,
	}
	asavCounter = []byte{
		0x63, 0x70, 0xed, 0xc3, 0xc5, 0x8a, 0xa5, 0x6e,
		0xaa, 0xc4, 0x55, 0x0b, 0x68, 0x55, 0x6e, 0x06,
	}
	asavInnerState = [8]uint32{0x4710EAAA, 0x037CCC2C, 0x6F0951E4, 0xF47E5CAB, 0x4336B48A, 0xD406CCBD, 0xFFB06142, 0x3AB12B69}
	asavOuterState = [8]uint32{0x249F1D72, 0x38AF7FB4, 0xFB751A8B, 0x18CC9974, 0x1983CA88, 0x9600194A, 0x1F423665, 0x81B17751}
	asavK256       = [64]uint32{
		0x428a2f98, 0x71374491, 0xb5c0fbcf, 0xe9b5dba5, 0x3956c25b, 0x59f111f1, 0x923f82a4, 0xab1c5ed5,
		0xd807aa98, 0x12835b01, 0x243185be, 0x550c7dc3, 0x72be5d74, 0x80deb1fe, 0x9bdc06a7, 0xc19bf174,
		0xe49b69c1, 0xefbe4786, 0x0fc19dc6, 0x240ca1cc, 0x2de92c6f, 0x4a7484aa, 0x5cb0a9dc, 0x76f988da,
		0x983e5152, 0xa831c66d, 0xb00327c8, 0xbf597fc7, 0xc6e00bf3, 0xd5a79147, 0x06ca6351, 0x14292967,
		0x27b70a85, 0x2e1b2138, 0x4d2c6dfc, 0x53380d13, 0x650a7354, 0x766a0abb, 0x81c2c92e, 0x92722c85,
		0xa2bfe8a1, 0xa81a664b, 0xc24b8b70, 0xc76c51a3, 0xd192e819, 0xd6990624, 0xf40e3585, 0x106aa070,
		0x19a4c116, 0x1e376c08, 0x2748774c, 0x34b0bcb5, 0x391c0cb3, 0x4ed8aa4a, 0x5b9cca4f, 0x682e6ff3,
		0x748f82ee, 0x78a5636f, 0x84c87814, 0x8cc70208, 0x90befffa, 0xa4506ceb, 0xbef9a3f7, 0xc67178f2,
	}
	asavStoryLeafPattern = regexp.MustCompile(`(?i)^(SARC[0-9]{4}|memory\.dat)$`)
)

type asavInfo struct {
	payloadLen int
	jsavLen    int
	flags      uint32
	end        int
	checksumOK bool
	timestamp  uint32
}

func asavCTR(data []byte) []byte {
	block, err := aes.NewCipher(asavKey)
	if err != nil {
		panic(fmt.Sprintf("asav AES setup: %v", err))
	}
	stream := cipher.NewCTR(block, asavCounter)
	result := make([]byte, len(data))
	stream.XORKeyStream(result, data)
	return result
}

func asavSHA256Resume(state [8]uint32, message []byte) [32]byte {
	total := 64 + len(message)
	padLength := (56 - (total+1)%64 + 64) % 64
	padded := make([]byte, 0, len(message)+1+padLength+8)
	padded = append(padded, message...)
	padded = append(padded, 0x80)
	padded = append(padded, make([]byte, padLength)...)
	lengthBytes := make([]byte, 8)
	binary.BigEndian.PutUint64(lengthBytes, uint64(total)*8)
	padded = append(padded, lengthBytes...)
	for offset := 0; offset < len(padded); offset += 64 {
		state = asavCompress(state, padded[offset:offset+64])
	}
	var digest [32]byte
	for index, word := range state {
		binary.BigEndian.PutUint32(digest[index*4:index*4+4], word)
	}
	return digest
}

func asavCompress(state [8]uint32, block []byte) [8]uint32 {
	var words [64]uint32
	for index := 0; index < 16; index++ {
		words[index] = binary.BigEndian.Uint32(block[index*4 : index*4+4])
	}
	for index := 16; index < 64; index++ {
		x, y := words[index-15], words[index-2]
		s0 := bits.RotateLeft32(x, 25) ^ bits.RotateLeft32(x, 14) ^ (x >> 3)
		s1 := bits.RotateLeft32(y, 15) ^ bits.RotateLeft32(y, 13) ^ (y >> 10)
		words[index] = words[index-16] + s0 + words[index-7] + s1
	}
	a, b, c, d, e, f, g, h := state[0], state[1], state[2], state[3], state[4], state[5], state[6], state[7]
	for index := 0; index < 64; index++ {
		s1 := bits.RotateLeft32(e, 26) ^ bits.RotateLeft32(e, 21) ^ bits.RotateLeft32(e, 7)
		ch := (e & f) ^ (^e & g)
		temp1 := h + s1 + ch + asavK256[index] + words[index]
		s0 := bits.RotateLeft32(a, 30) ^ bits.RotateLeft32(a, 19) ^ bits.RotateLeft32(a, 10)
		maj := (a & b) ^ (a & c) ^ (b & c)
		h, g, f, e, d, c, b, a = g, f, e, d+temp1, c, b, a, temp1+s0+maj
	}
	return [8]uint32{
		state[0] + a, state[1] + b, state[2] + c, state[3] + d,
		state[4] + e, state[5] + f, state[6] + g, state[7] + h,
	}
}

func asavTag(covered []byte) [32]byte {
	inner := asavSHA256Resume(asavInnerState, covered)
	return asavSHA256Resume(asavOuterState, inner[:])
}

func asavChecksum(head []byte) uint32 {
	sample := make([]byte, asavHeaderSize)
	copy(sample, head[:asavHeaderSize])
	copy(sample[0x160:0x164], []byte{0, 0, 0, 0})
	value := uint32(0x4BF672ED)
	for _, raw := range sample {
		value += uint32(int32(int8(raw)))
		value += value << 10
		value ^= value >> 6
	}
	value += value << 3
	value ^= value >> 11
	value += value << 15
	return value
}

func asavHeader(data []byte) (asavInfo, error) {
	if len(data) < asavHeaderSize || string(data[:4]) != "ASAV" {
		return asavInfo{}, fmt.Errorf("not an ASAV file")
	}
	a := binary.LittleEndian.Uint32(data[4:8])
	b := binary.LittleEndian.Uint32(data[8:12])
	mode := binary.LittleEndian.Uint32(data[12:16])
	flags := binary.LittleEndian.Uint32(data[16:20])
	size := binary.LittleEndian.Uint32(data[20:24])
	payload := binary.LittleEndian.Uint32(data[24:28])
	plain := binary.LittleEndian.Uint32(data[28:32])
	end := binary.LittleEndian.Uint32(data[0x168:0x16c])
	if a != 1 || b != 1 || mode != 3 || size != asavHeaderSize ||
		flags&^(asavEncrypted|asavIntegrity) != 0 ||
		payload <= asavHeaderSize || plain <= asavHeaderSize {
		return asavInfo{}, fmt.Errorf("unsupported ASAV header")
	}
	if uint64(plain-asavHeaderSize) > asavMaxJSAVSize {
		return asavInfo{}, fmt.Errorf("ASAV JSAV payload exceeds 64 MiB")
	}
	return asavInfo{
		payloadLen: int(payload - asavHeaderSize),
		jsavLen:    int(plain - asavHeaderSize),
		flags:      flags,
		end:        int(end),
		checksumOK: asavChecksum(data) == binary.LittleEndian.Uint32(data[0x160:0x164]),
		timestamp:  binary.LittleEndian.Uint32(data[0x20:0x24]),
	}, nil
}

func asavTrailerLength(flags uint32) int {
	if flags&(asavEncrypted|asavIntegrity) != 0 {
		return asavTagLength
	}
	return 0
}

func asavBody(data []byte, info asavInfo) ([]byte, error) {
	trailer := asavTrailerLength(info.flags)
	if info.end < asavHeaderSize+trailer || info.end > len(data) {
		return nil, fmt.Errorf("ASAV payload is truncated")
	}
	body := append([]byte(nil), data[asavHeaderSize:info.end-trailer]...)
	if info.flags&asavEncrypted != 0 {
		if len(body) == 0 || len(body)%16 != 0 {
			return nil, fmt.Errorf("ASAV ciphertext length is not a multiple of 16")
		}
		body = asavCTR(body)
		padding := int(body[len(body)-1])
		if padding < 1 || padding > 16 || padding > len(body) {
			return nil, fmt.Errorf("invalid ASAV payload padding")
		}
		for _, value := range body[len(body)-padding:] {
			if int(value) != padding {
				return nil, fmt.Errorf("invalid ASAV payload padding")
			}
		}
		body = body[:len(body)-padding]
	}
	if len(body) != info.payloadLen {
		return nil, fmt.Errorf("ASAV compressed size does not match the header")
	}
	return body, nil
}

func asavVerify(data []byte) []string {
	info, err := asavHeader(data)
	if err != nil {
		return []string{err.Error()}
	}
	var problems []string
	if !info.checksumOK {
		problems = append(problems, "header checksum does not match")
	}
	trailer := asavTrailerLength(info.flags)
	if !(asavHeaderSize+trailer < info.end && info.end <= len(data)) {
		problems = append(problems, "declared ASAV length does not fit the file")
	} else if info.flags&asavIntegrity != 0 {
		expected := asavTag(data[:info.end-asavTagLength])
		if !bytes.Equal(expected[:], data[info.end-asavTagLength:info.end]) {
			problems = append(problems, "integrity tag does not match")
		}
	}
	return problems
}

func asavDecode(data []byte) ([]byte, error) {
	info, err := asavHeader(data)
	if err != nil {
		return nil, err
	}
	body, err := asavBody(data, info)
	if err != nil {
		return nil, err
	}
	jsav, err := asavLZ4Decode(body, info.jsavLen)
	if err != nil {
		return nil, err
	}
	if len(jsav) < 4 || string(jsav[:4]) != "JSAV" {
		return nil, fmt.Errorf("decoded ASAV does not contain a JSAV save")
	}
	return jsav, nil
}

func asavLZ4Decode(source []byte, expected int) ([]byte, error) {
	out := make([]byte, 0, expected)
	index := 0
	length := len(source)
	for index < length {
		token := source[index]
		index++
		literalLength := int(token >> 4)
		if literalLength == 15 {
			for {
				if index >= length {
					return nil, fmt.Errorf("truncated LZ4 length")
				}
				extra := int(source[index])
				index++
				literalLength += extra
				if extra != 255 {
					break
				}
			}
		}
		if index+literalLength > length {
			return nil, fmt.Errorf("LZ4 literal run past end of payload")
		}
		if len(out)+literalLength > expected {
			return nil, fmt.Errorf("LZ4 output longer than header says")
		}
		out = append(out, source[index:index+literalLength]...)
		index += literalLength
		if index >= length {
			break
		}
		if index+2 > length {
			return nil, fmt.Errorf("truncated LZ4 offset")
		}
		offset := int(source[index]) | int(source[index+1])<<8
		index += 2
		if offset <= 0 || offset > len(out) {
			return nil, fmt.Errorf("bad LZ4 match offset")
		}
		matchLength := int(token&15) + 4
		if token&15 == 15 {
			for {
				if index >= length {
					return nil, fmt.Errorf("truncated LZ4 length")
				}
				extra := int(source[index])
				index++
				matchLength += extra
				if extra != 255 {
					break
				}
			}
		}
		if len(out)+matchLength > expected {
			return nil, fmt.Errorf("LZ4 output longer than header says")
		}
		start := len(out) - offset
		for count := 0; count < matchLength; count++ {
			out = append(out, out[start+count])
		}
	}
	if len(out) != expected {
		return nil, fmt.Errorf("LZ4 output size does not match header")
	}
	return out, nil
}

func asavAppendLZ4Length(out []byte, value int) []byte {
	for value >= 255 {
		out = append(out, 255)
		value -= 255
	}
	return append(out, byte(value))
}

func asavLZ4Compress(source []byte) []byte {
	length := len(source)
	out := make([]byte, 0, length/2)
	anchor, index := 0, 0
	end := length - 5
	limit := length - 12
	table := make(map[[4]byte]int)
	for index < limit {
		var key [4]byte
		copy(key[:], source[index:index+4])
		reference, found := table[key]
		table[key] = index
		if !found || index-reference > 0xFFFF {
			index++
			continue
		}
		for index > anchor && reference > 0 && source[index-1] == source[reference-1] {
			index--
			reference--
		}
		probe, match := index+4, reference+4
		for probe+32 <= end && bytes.Equal(source[probe:probe+32], source[match:match+32]) {
			probe += 32
			match += 32
		}
		for probe < end && source[probe] == source[match] {
			probe++
			match++
		}
		literals := source[anchor:index]
		literalLength := len(literals)
		matchLength := probe - index - 4
		token := byte(minInt(literalLength, 15)<<4) | byte(minInt(matchLength, 15))
		out = append(out, token)
		if literalLength >= 15 {
			out = asavAppendLZ4Length(out, literalLength-15)
		}
		out = append(out, literals...)
		offset := index - reference
		out = append(out, byte(offset), byte(offset>>8))
		if matchLength >= 15 {
			out = asavAppendLZ4Length(out, matchLength-15)
		}
		if probe-2 > index {
			var next [4]byte
			copy(next[:], source[probe-2:probe+2])
			table[next] = probe - 2
		}
		index = probe
		anchor = probe
	}
	literals := source[anchor:]
	out = append(out, byte(minInt(len(literals), 15)<<4))
	if len(literals) >= 15 {
		out = asavAppendLZ4Length(out, len(literals)-15)
	}
	out = append(out, literals...)
	return out
}

func minInt(left, right int) int {
	if left < right {
		return left
	}
	return right
}

func asavHeaderSlot(data []byte) []byte {
	if len(data) < 0x148 {
		return nil
	}
	slot := data[0x128:0x148]
	if end := bytes.IndexByte(slot, 0); end >= 0 {
		slot = slot[:end]
	}
	return append([]byte(nil), slot...)
}

func asavEncodeStory(jsav, template []byte, name string) ([]byte, error) {
	autosave := asavStoryLeafPattern.MatchString(name) && len(name) == len("memory.dat") && bytes.EqualFold([]byte(name), []byte("memory.dat"))
	if _, err := asavHeader(template); err != nil {
		return nil, err
	}
	slot := asavHeaderSlot(template)
	if !autosave && !bytes.EqualFold(slot, []byte(name)) {
		return nil, fmt.Errorf("%s: the ASAV header names a different manual slot", name)
	}
	return asavEncode(jsav, template, &autosave, nil)
}

func asavEncode(jsav, template []byte, autosave *bool, newSlot []byte) ([]byte, error) {
	info, err := asavHeader(template)
	if err != nil {
		return nil, err
	}
	if info.flags != asavEncrypted|asavIntegrity {
		return nil, fmt.Errorf("template ASAV is not encrypted and signed")
	}
	if problems := asavVerify(template); len(problems) > 0 {
		return nil, fmt.Errorf("invalid ASAV template: %s", problems[0])
	}
	if len(jsav) < 4 || string(jsav[:4]) != "JSAV" {
		return nil, fmt.Errorf("invalid JSAV payload")
	}
	isAutosave := false
	if autosave != nil {
		isAutosave = *autosave
	} else {
		slot := asavHeaderSlot(template)
		isAutosave = bytes.Equal(slot, []byte("SARC0015")) && len(template) == 2*1024*1024
	}
	compressed, err := asavBody(template, info)
	if err != nil {
		return nil, err
	}
	if len(jsav) != info.jsavLen {
		compressed = asavLZ4Compress(jsav)
	} else if decoded, decodeErr := asavLZ4Decode(compressed, info.jsavLen); decodeErr != nil || !bytes.Equal(decoded, jsav) {
		compressed = asavLZ4Compress(jsav)
	}
	if decoded, decodeErr := asavLZ4Decode(compressed, len(jsav)); decodeErr != nil || !bytes.Equal(decoded, jsav) {
		return nil, fmt.Errorf("LZ4 self-check failed")
	}
	padding := 16 - len(compressed)%16
	padded := make([]byte, len(compressed)+padding)
	copy(padded, compressed)
	for index := len(compressed); index < len(padded); index++ {
		padded[index] = byte(padding)
	}
	ciphertext := asavCTR(padded)
	head := append([]byte(nil), template[:asavHeaderSize]...)
	if newSlot != nil {
		if isAutosave || len(newSlot) != 8 || !bytes.HasPrefix(newSlot, []byte("SARC")) {
			return nil, fmt.Errorf("invalid destination manual slot")
		}
		for _, value := range newSlot[4:] {
			if value < '0' || value > '9' {
				return nil, fmt.Errorf("invalid destination manual slot")
			}
		}
		copy(head[0x128:0x130], newSlot)
	}
	binary.LittleEndian.PutUint32(head[0x18:0x1c], uint32(asavHeaderSize+len(compressed)))
	binary.LittleEndian.PutUint32(head[0x1c:0x20], uint32(asavHeaderSize+len(jsav)))
	binary.LittleEndian.PutUint32(head[0x168:0x16c], uint32(asavHeaderSize+len(ciphertext)+asavTagLength))
	binary.LittleEndian.PutUint32(head[0x160:0x164], asavChecksum(head))
	covered := make([]byte, 0, len(head)+len(ciphertext))
	covered = append(covered, head...)
	covered = append(covered, ciphertext...)
	tag := asavTag(covered)
	out := append(covered, tag[:]...)
	if isAutosave {
		const capacity = 2 * 1024 * 1024
		if len(template) != capacity || len(out) > capacity {
			return nil, fmt.Errorf("ASAV does not fit the 2 MiB autosave container")
		}
		out = append(out, template[len(out):capacity]...)
	}
	if problems := asavVerify(out); len(problems) > 0 {
		return nil, fmt.Errorf("re-encoded ASAV failed verification: %s", problems[0])
	}
	decoded, err := asavDecode(out)
	if err != nil || !bytes.Equal(decoded, jsav) {
		return nil, fmt.Errorf("re-encoded ASAV failed content check")
	}
	return out, nil
}

func unwrapSlayer(data []byte) (string, []byte, error) {
	if len(data) < 24 || string(data[:8]) != "SLAYER1\x00" {
		return "", nil, fmt.Errorf("invalid SLAYER1 wrapper")
	}
	version := binary.LittleEndian.Uint32(data[8:12])
	nameLength := binary.LittleEndian.Uint32(data[12:16])
	offset := 24 + int(nameLength)
	if version != 1 || nameLength < 1 || nameLength > 1024 || offset > len(data) {
		return "", nil, fmt.Errorf("invalid SLAYER1 header")
	}
	name := string(data[16 : 16+int(nameLength)])
	size := binary.LittleEndian.Uint64(data[offset-8 : offset])
	payload := append([]byte(nil), data[offset:]...)
	if !asavStoryLeafPattern.MatchString(name) ||
		bytes.ContainsAny([]byte(name), `/\`) ||
		size != uint64(len(payload)) ||
		len(payload) < 4 || string(payload[:4]) != "ASAV" {
		return "", nil, fmt.Errorf("invalid SLAYER1 story payload")
	}
	return name, payload, nil
}

func replaceStoryWrapper(data, payload []byte) ([]byte, error) {
	name, original, err := unwrapSlayer(data)
	if err != nil {
		return nil, err
	}
	sizeOffset := len(data) - len(original) - 8
	updated := make([]byte, 0, sizeOffset+8+len(payload))
	updated = append(updated, data[:sizeOffset]...)
	lengthBytes := make([]byte, 8)
	binary.LittleEndian.PutUint64(lengthBytes, uint64(len(payload)))
	updated = append(updated, lengthBytes...)
	updated = append(updated, payload...)
	checkName, checkPayload, err := unwrapSlayer(updated)
	if err != nil || checkName != name || !bytes.Equal(checkPayload, payload) {
		return nil, fmt.Errorf("rebuilt SLAYER1 wrapper failed verification")
	}
	return updated, nil
}
