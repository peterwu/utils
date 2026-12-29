package llamactl

import (
	"bytes"
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type ggufKV struct {
	key     string
	vtype   uint32
	payload []byte
}

func ggufString(version uint32, s string) []byte {
	var b bytes.Buffer
	if version == 3 {
		binary.Write(&b, binary.LittleEndian, uint64(len(s)))
	} else {
		binary.Write(&b, binary.LittleEndian, uint32(len(s)))
	}
	b.WriteString(s)
	return b.Bytes()
}

func ggufU32(v uint32) []byte {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	return b[:]
}

func ggufI32(v int32) []byte {
	return ggufU32(uint32(v))
}

func buildGGUF(version uint32, kvs []ggufKV) []byte {
	var b bytes.Buffer
	b.WriteString("GGUF")
	binary.Write(&b, binary.LittleEndian, version)
	if version == 3 {
		binary.Write(&b, binary.LittleEndian, uint64(0))
		binary.Write(&b, binary.LittleEndian, uint64(len(kvs)))
	} else {
		binary.Write(&b, binary.LittleEndian, uint32(0))
		binary.Write(&b, binary.LittleEndian, uint32(len(kvs)))
	}
	for _, kv := range kvs {
		b.Write(ggufString(version, kv.key))
		binary.Write(&b, binary.LittleEndian, kv.vtype)
		b.Write(kv.payload)
	}
	return b.Bytes()
}

func writeGGUFFile(t *testing.T, data []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "model.gguf")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestReadGGUFMetadataV3(t *testing.T) {
	stringKV := func(key, value string) ggufKV {
		return ggufKV{key, 8, ggufString(3, value)}
	}
	arrayPayload := func(etype uint32, items ...[]byte) []byte {
		var b bytes.Buffer
		binary.Write(&b, binary.LittleEndian, etype)
		binary.Write(&b, binary.LittleEndian, uint64(len(items)))
		for _, item := range items {
			b.Write(item)
		}
		return b.Bytes()
	}
	var u64Bytes [8]byte
	binary.LittleEndian.PutUint64(u64Bytes[:], 1<<40)
	var i64Bytes [8]byte
	negOne := ^uint64(0)
	binary.LittleEndian.PutUint64(i64Bytes[:], negOne<<40)
	var f32Bytes [4]byte
	binary.LittleEndian.PutUint32(f32Bytes[:],
		math.Float32bits(1.5))
	var f64Bytes [8]byte
	binary.LittleEndian.PutUint64(f64Bytes[:],
		math.Float64bits(2.25))
	var u16Bytes [2]byte
	binary.LittleEndian.PutUint16(u16Bytes[:], 65000)
	var i16Bytes [2]byte
	binary.LittleEndian.PutUint16(i16Bytes[:], uint16(0xfb2e))
	var u32Bytes [4]byte
	binary.LittleEndian.PutUint32(u32Bytes[:], 4000000000)

	kvs := []ggufKV{
		stringKV("general.architecture", "llama"),
		{key: "llama.context_length", vtype: 4,
			payload: ggufU32(8192)},
		stringKV("general.name", "Test Model"),
		{key: "other.context_length", vtype: 5,
			payload: ggufI32(4096)},
		{key: "array.mtp.tokens", vtype: 9,
			payload: arrayPayload(8,
				ggufString(3, "a"), ggufString(3, "b"))},
		{key: "u8", vtype: 0, payload: []byte{200}},
		{key: "i8", vtype: 1, payload: []byte{0xfb}},
		{key: "u16", vtype: 2, payload: u16Bytes[:]},
		{key: "i16", vtype: 3, payload: i16Bytes[:]},
		{key: "u32", vtype: 4, payload: u32Bytes[:]},
		{key: "i32", vtype: 5, payload: ggufI32(-1234567)},
		{key: "f32", vtype: 6, payload: f32Bytes[:]},
		{key: "b", vtype: 7, payload: []byte{1}},
		{key: "u64", vtype: 10, payload: u64Bytes[:]},
		{key: "i64", vtype: 11, payload: i64Bytes[:]},
		{key: "f64", vtype: 12, payload: f64Bytes[:]},
	}
	path := writeGGUFFile(t, buildGGUF(3, kvs))
	meta, err := readGGUFMetadata(path)
	if err != nil {
		t.Fatalf("readGGUFMetadata: %v", err)
	}
	if meta.Arch != "llama" {
		t.Errorf("Arch = %#v, want llama", meta.Arch)
	}
	if got, ok := meta.NativeCtx.(int64); !ok || got != 8192 {
		t.Errorf("NativeCtx = %#v, want int64(8192)",
			meta.NativeCtx)
	}
	if meta.Name != "Test Model" {
		t.Errorf("Name = %#v, want Test Model", meta.Name)
	}
	if !meta.EmbeddedDraft {
		t.Error("EmbeddedDraft = false, want true")
	}
	if _, exists := meta.Meta["array.mtp.tokens"]; exists {
		t.Error("array key should not be stored in metadata")
	}
	checks := map[string]any{
		"u8":  int64(200),
		"i8":  int64(-5),
		"u16": int64(65000),
		"i16": int64(-1234),
		"u32": int64(4000000000),
		"i32": int64(-1234567),
		"f32": float64(1.5),
		"b":   true,
		"u64": uint64(1 << 40),
		"i64": int64(-1 << 40),
		"f64": float64(2.25),
	}
	for key, want := range checks {
		if got, ok := meta.Meta[key]; !ok || got != want {
			t.Errorf("meta[%q] = %#v, want %#v", key, got, want)
		}
	}
}

func TestReadGGUFMetadataV2AndFallback(t *testing.T) {
	kvs := []ggufKV{
		{key: "mystery.context_length", vtype: 4,
			payload: ggufU32(2048)},
		{key: "general.name", vtype: 8,
			payload: ggufString(2, "Legacy")},
	}
	path := writeGGUFFile(t, buildGGUF(2, kvs))
	meta, err := readGGUFMetadata(path)
	if err != nil {
		t.Fatalf("readGGUFMetadata: %v", err)
	}
	if meta.Arch != nil {
		t.Errorf("Arch = %#v, want nil", meta.Arch)
	}
	if got, ok := meta.NativeCtx.(int64); !ok || got != 2048 {
		t.Errorf("NativeCtx = %#v, want int64(2048)",
			meta.NativeCtx)
	}
	if meta.Name != "Legacy" {
		t.Errorf("Name = %#v, want Legacy", meta.Name)
	}
	if meta.EmbeddedDraft {
		t.Error("EmbeddedDraft = true, want false")
	}
}

func TestReadGGUFMetadataErrors(t *testing.T) {
	notGGUF := writeGGUFFile(t, []byte("NOPE1234"))
	_, err := readGGUFMetadata(notGGUF)
	if err == nil ||
		err.Error() != notGGUF+": not a GGUF file" {
		t.Fatalf("err = %v, want not a GGUF file", err)
	}

	version1 := writeGGUFFile(t, buildGGUF(1, nil))
	_, err = readGGUFMetadata(version1)
	if err == nil ||
		!strings.HasSuffix(err.Error(),
			": unsupported GGUF version 1") {
		t.Fatalf("err = %v, want unsupported version 1", err)
	}
}
