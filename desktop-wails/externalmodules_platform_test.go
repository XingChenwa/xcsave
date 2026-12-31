package main

import (
	"bytes"
	"debug/macho"
	"encoding/binary"
	"testing"
)

func TestMacModuleHeaders(t *testing.T) {
	thin := func(cpu macho.Cpu) []byte {
		buf := binary.LittleEndian.AppendUint32(nil, macho.Magic64)
		return binary.LittleEndian.AppendUint32(buf, uint32(cpu))
	}
	fat := binary.BigEndian.AppendUint32(nil, macho.MagicFat)
	fat = binary.BigEndian.AppendUint32(fat, 2)
	for _, cpu := range []macho.Cpu{macho.CpuArm64, macho.CpuAmd64} {
		fat = binary.BigEndian.AppendUint32(fat, uint32(cpu))
		fat = append(fat, make([]byte, 16)...)
	}
	for _, tc := range []struct {
		name       string
		header     []byte
		arm, intel bool
	}{
		{"script", []byte("#!/bin/sh\n"), true, true},
		{"Apple Silicon only", thin(macho.CpuArm64), true, false},
		{"Intel or Rosetta", thin(macho.CpuAmd64), true, true},
		{"universal", fat, true, true},
		{"short", fat[:13], false, false},
		{"Windows", []byte("MZ\x90\x00\x00\x00\x00\x00"), false, false},
		{"Linux", []byte("\x7fELF\x02\x01\x01\x00"), false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for arch, want := range map[string]bool{"arm64": tc.arm, "amd64": tc.intel} {
				if err := checkMacModuleHeader(bytes.NewReader(tc.header), arch); (err == nil) != want {
					t.Fatalf("%s compatible=%v, err=%v", arch, want, err)
				}
			}
		})
	}
}
