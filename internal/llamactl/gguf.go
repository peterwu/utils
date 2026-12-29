package llamactl

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strings"
)

type ggufType struct {
	size int
	kind byte // 'u', 'i', 'f', 'b'
}

var ggufTypes = map[uint32]ggufType{
	0:  {1, 'u'},
	1:  {1, 'i'},
	2:  {2, 'u'},
	3:  {2, 'i'},
	4:  {4, 'u'},
	5:  {4, 'i'},
	6:  {4, 'f'},
	7:  {1, 'b'},
	10: {8, 'u'},
	11: {8, 'i'},
	12: {8, 'f'},
}

type ggufReader struct {
	f       *os.File
	path    string
	version uint32
	kvCount uint64
}

func openGGUF(path string) (*ggufReader, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	r := &ggufReader{f: f, path: path}
	magic := make([]byte, 4)
	n, _ := io.ReadFull(f, magic)
	if n != 4 || string(magic) != "GGUF" {
		f.Close()
		return nil, fmt.Errorf("%s: not a GGUF file", path)
	}
	version, err := r.readU32()
	if err != nil {
		f.Close()
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	r.version = version
	if version == 3 {
		if _, err := r.readU64(); err != nil {
			f.Close()
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		r.kvCount, err = r.readU64()
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("%s: %w", path, err)
		}
	} else if version == 2 {
		if _, err := r.readU32(); err != nil {
			f.Close()
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		count, err := r.readU32()
		if err != nil {
			f.Close()
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		r.kvCount = uint64(count)
	} else {
		f.Close()
		return nil, fmt.Errorf("%s: unsupported GGUF version %d",
			path, version)
	}
	return r, nil
}

func (r *ggufReader) readN(n int) ([]byte, error) {
	buf := make([]byte, n)
	if _, err := io.ReadFull(r.f, buf); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, io.ErrUnexpectedEOF
		}
		return nil, err
	}
	return buf, nil
}

func (r *ggufReader) readU32() (uint32, error) {
	buf, err := r.readN(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(buf), nil
}

func (r *ggufReader) readU64() (uint64, error) {
	buf, err := r.readN(8)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint64(buf), nil
}

func (r *ggufReader) readStringLen() (uint64, error) {
	if r.version == 3 {
		return r.readU64()
	}
	n, err := r.readU32()
	return uint64(n), err
}

func (r *ggufReader) readString() (string, error) {
	n, err := r.readStringLen()
	if err != nil {
		return "", err
	}
	if n > uint64(math.MaxInt) {
		return "", errors.New("string too large")
	}
	buf, err := r.readN(int(n))
	if err != nil {
		return "", err
	}
	return decodeUTF8Replace(buf), nil
}

func (r *ggufReader) skipString() error {
	n, err := r.readStringLen()
	if err != nil {
		return err
	}
	if n > math.MaxInt64 {
		return errors.New("string too large")
	}
	_, err = r.f.Seek(int64(n), io.SeekCurrent)
	return err
}

func (r *ggufReader) readValue(vtype uint32, store bool) (
	any, error) {
	if vtype == 8 {
		if store {
			return r.readString()
		}
		return nil, r.skipString()
	}
	if vtype == 9 {
		etype, err := r.readU32()
		if err != nil {
			return nil, err
		}
		var count uint64
		if r.version == 3 {
			count, err = r.readU64()
		} else {
			var c32 uint32
			c32, err = r.readU32()
			count = uint64(c32)
		}
		if err != nil {
			return nil, err
		}
		if store {
			var items []any
			for i := uint64(0); i < count; i++ {
				item, err := r.readValue(etype, true)
				if err != nil {
					return nil, err
				}
				items = append(items, item)
			}
			return items, nil
		}
		if etype == 8 {
			for i := uint64(0); i < count; i++ {
				if err := r.skipString(); err != nil {
					return nil, err
				}
			}
		} else if t, ok := ggufTypes[etype]; ok {
			_, err := r.f.Seek(int64(count)*int64(t.size),
				io.SeekCurrent)
			if err != nil {
				return nil, err
			}
		} else if etype == 9 {
			for i := uint64(0); i < count; i++ {
				if _, err := r.readValue(etype, false); err != nil {
					return nil, err
				}
			}
		}
		return nil, nil
	}
	t, ok := ggufTypes[vtype]
	if !ok {
		return nil, fmt.Errorf("unsupported GGUF value type %d",
			vtype)
	}
	if !store {
		_, err := r.f.Seek(int64(t.size), io.SeekCurrent)
		return nil, err
	}
	buf, err := r.readN(t.size)
	if err != nil {
		return nil, err
	}
	switch t.kind {
	case 'u':
		switch t.size {
		case 1:
			return int64(buf[0]), nil
		case 2:
			return int64(binary.LittleEndian.Uint16(buf)), nil
		case 4:
			return int64(binary.LittleEndian.Uint32(buf)), nil
		default:
			return binary.LittleEndian.Uint64(buf), nil
		}
	case 'i':
		switch t.size {
		case 1:
			return int64(int8(buf[0])), nil
		case 2:
			return int64(int16(binary.LittleEndian.Uint16(buf))), nil
		case 4:
			return int64(int32(binary.LittleEndian.Uint32(buf))),
				nil
		default:
			return int64(binary.LittleEndian.Uint64(buf)), nil
		}
	case 'f':
		if t.size == 4 {
			bits := binary.LittleEndian.Uint32(buf)
			return float64(math.Float32frombits(bits)), nil
		}
		bits := binary.LittleEndian.Uint64(buf)
		return math.Float64frombits(bits), nil
	default:
		return buf[0] != 0, nil
	}
}

func (r *ggufReader) metadata() (map[string]any, []string,
	[]string, error) {
	meta := map[string]any{}
	var metaOrder []string
	var keys []string
	for i := uint64(0); i < r.kvCount; i++ {
		key, err := r.readString()
		if err != nil {
			return nil, nil, nil, err
		}
		keys = append(keys, key)
		vtype, err := r.readU32()
		if err != nil {
			return nil, nil, nil, err
		}
		value, err := r.readValue(vtype, vtype != 9)
		if err != nil {
			return nil, nil, nil, err
		}
		if vtype != 9 {
			if _, exists := meta[key]; !exists {
				metaOrder = append(metaOrder, key)
			}
			meta[key] = value
		}
	}
	return meta, metaOrder, keys, nil
}

type ggufMetadata struct {
	Arch          any
	NativeCtx     any
	Name          any
	EmbeddedDraft bool
	Meta          map[string]any
}

func isPyIntValue(v any) bool {
	switch v.(type) {
	case int64, uint64, bool:
		return true
	}
	return false
}

func readGGUFMetadata(path string) (*ggufMetadata, error) {
	reader, err := openGGUF(path)
	if err != nil {
		return nil, err
	}
	defer reader.f.Close()
	meta, order, keys, err := reader.metadata()
	if err != nil {
		return nil, err
	}
	arch, hasArch := meta["general.architecture"]
	if !hasArch {
		arch = nil
	}
	var native any
	if isTruthy(arch) {
		if v, ok := meta[pyStr(arch)+".context_length"]; ok {
			native = v
		}
	}
	if native == nil {
		for _, k := range order {
			if strings.HasSuffix(k, ".context_length") &&
				isPyIntValue(meta[k]) {
				native = meta[k]
				break
			}
		}
	}
	embedded := false
	for _, k := range keys {
		lower := strings.ToLower(k)
		if strings.Contains(lower, "mtp") ||
			strings.Contains(lower, "nextn") {
			embedded = true
			break
		}
	}
	name := meta["general.name"]
	return &ggufMetadata{
		Arch:          arch,
		NativeCtx:     native,
		Name:          name,
		EmbeddedDraft: embedded,
		Meta:          meta,
	}, nil
}
