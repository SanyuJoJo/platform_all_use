// Package licensecodec 实现 License v3 密封信封的编解码。
//
// 本包只负责：CBOR、固定头、Base64url、CRC、信封组装/拆分。
// 国密运算通过 Crypto 接口调用 license_core，不在 Go 里重复实现。
package licensecodec

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"reflect"
	"sort"
)

// 本文件是一个最小确定性 CBOR 实现（RFC 8949）。
// 只支持信封需要的类型：nil/bool/int/string/[]byte/array/map。

const (
	cborMaxDepth = 32
	cborMaxItems = 1 << 20
	cborMaxBytes = 8 << 20
)

var errCBOR = errors.New("cbor: invalid encoding")

// MarshalCanonical 把 map/array/基础类型编码为确定性 CBOR。
func MarshalCanonical(v any) ([]byte, error) {
	var buf bytes.Buffer
	if err := encodeValue(&buf, v, 0); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func encodeValue(buf *bytes.Buffer, v any, depth int) error {
	if depth > cborMaxDepth {
		return errors.New("cbor: too deeply nested")
	}
	if v == nil {
		buf.WriteByte(0xf6)
		return nil
	}
	switch x := v.(type) {
	case bool:
		if x {
			buf.WriteByte(0xf5)
		} else {
			buf.WriteByte(0xf4)
		}
		return nil
	case string:
		return encodeString(buf, x)
	case []byte:
		writeHead(buf, 2, uint64(len(x)))
		buf.Write(x)
		return nil
	case int:
		return encodeInt(buf, int64(x))
	case int64:
		return encodeInt(buf, x)
	case uint64:
		return encodeUint(buf, x)
	case float64:
		if x != math.Trunc(x) {
			return errors.New("cbor: float not supported")
		}
		return encodeInt(buf, int64(x))
	}

	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Slice, reflect.Array:
		n := rv.Len()
		writeHead(buf, 4, uint64(n))
		for i := 0; i < n; i++ {
			if err := encodeValue(buf, rv.Index(i).Interface(), depth+1); err != nil {
				return err
			}
		}
		return nil
	case reflect.Map:
		if rv.Type().Key().Kind() != reflect.String {
			return errors.New("cbor: map key must be string")
		}
		type kv struct {
			key []byte
			val any
		}
		items := make([]kv, 0, rv.Len())
		iter := rv.MapRange()
		for iter.Next() {
			k := iter.Key().String()
			kb, err := marshalKey(k)
			if err != nil {
				return err
			}
			items = append(items, kv{key: kb, val: iter.Value().Interface()})
		}
		sort.Slice(items, func(i, j int) bool {
			if len(items[i].key) != len(items[j].key) {
				return len(items[i].key) < len(items[j].key)
			}
			return bytes.Compare(items[i].key, items[j].key) < 0
		})
		writeHead(buf, 5, uint64(len(items)))
		for _, it := range items {
			buf.Write(it.key)
			if err := encodeValue(buf, it.val, depth+1); err != nil {
				return err
			}
		}
		return nil
	default:
		return fmt.Errorf("cbor: unsupported type %T", v)
	}
}

func marshalKey(k string) ([]byte, error) {
	var b bytes.Buffer
	if err := encodeString(&b, k); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

func encodeString(buf *bytes.Buffer, s string) error {
	writeHead(buf, 3, uint64(len(s)))
	buf.WriteString(s)
	return nil
}

func encodeInt(buf *bytes.Buffer, x int64) error {
	if x >= 0 {
		writeHead(buf, 0, uint64(x))
	} else {
		writeHead(buf, 1, uint64(-x-1))
	}
	return nil
}

func encodeUint(buf *bytes.Buffer, x uint64) error {
	writeHead(buf, 0, x)
	return nil
}

func writeHead(buf *bytes.Buffer, major byte, n uint64) {
	switch {
	case n < 24:
		buf.WriteByte(major<<5 | byte(n))
	case n <= 0xff:
		buf.WriteByte(major<<5 | 24)
		buf.WriteByte(byte(n))
	case n <= 0xffff:
		buf.WriteByte(major<<5 | 25)
		var b [2]byte
		binary.BigEndian.PutUint16(b[:], uint16(n))
		buf.Write(b[:])
	case n <= 0xffffffff:
		buf.WriteByte(major<<5 | 26)
		var b [4]byte
		binary.BigEndian.PutUint32(b[:], uint32(n))
		buf.Write(b[:])
	default:
		buf.WriteByte(major<<5 | 27)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], n)
		buf.Write(b[:])
	}
}

// Unmarshal 解码 CBOR 到 map[string]any / []any / 基础类型。
func Unmarshal(data []byte) (any, error) {
	d := &decoder{data: data}
	v, err := d.value(0)
	if err != nil {
		return nil, err
	}
	if d.off != len(data) {
		return nil, errors.New("cbor: trailing bytes")
	}
	return v, nil
}

type decoder struct {
	data  []byte
	off   int
	items int
}

func (d *decoder) value(depth int) (any, error) {
	if depth > cborMaxDepth {
		return nil, errors.New("cbor: too deeply nested")
	}
	if d.off >= len(d.data) {
		return nil, errCBOR
	}
	if d.items++; d.items > cborMaxItems {
		return nil, errors.New("cbor: too many items")
	}
	b := d.data[d.off]
	d.off++
	major := b >> 5
	minor := b & 0x1f

	switch major {
	case 0:
		n, err := d.uint(minor)
		if err != nil {
			return nil, err
		}
		if n > math.MaxInt64 {
			return nil, errors.New("cbor: uint overflow")
		}
		return int64(n), nil
	case 1:
		n, err := d.uint(minor)
		if err != nil {
			return nil, err
		}
		if n > math.MaxInt64 {
			return nil, errors.New("cbor: negint overflow")
		}
		return -1 - int64(n), nil
	case 2:
		n, err := d.uint(minor)
		if err != nil {
			return nil, err
		}
		if n > cborMaxBytes || d.off+int(n) > len(d.data) {
			return nil, errCBOR
		}
		out := make([]byte, n)
		copy(out, d.data[d.off:d.off+int(n)])
		d.off += int(n)
		return out, nil
	case 3:
		n, err := d.uint(minor)
		if err != nil {
			return nil, err
		}
		if n > cborMaxBytes || d.off+int(n) > len(d.data) {
			return nil, errCBOR
		}
		out := string(d.data[d.off : d.off+int(n)])
		d.off += int(n)
		return out, nil
	case 4:
		n, err := d.uint(minor)
		if err != nil {
			return nil, err
		}
		if n > cborMaxItems {
			return nil, errors.New("cbor: array too large")
		}
		arr := make([]any, 0, n)
		for i := uint64(0); i < n; i++ {
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			arr = append(arr, v)
		}
		return arr, nil
	case 5:
		n, err := d.uint(minor)
		if err != nil {
			return nil, err
		}
		if n > cborMaxItems {
			return nil, errors.New("cbor: map too large")
		}
		m := make(map[string]any, n)
		for i := uint64(0); i < n; i++ {
			k, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			ks, ok := k.(string)
			if !ok {
				return nil, errors.New("cbor: map key must be string")
			}
			v, err := d.value(depth + 1)
			if err != nil {
				return nil, err
			}
			if _, exists := m[ks]; exists {
				return nil, errors.New("cbor: duplicate map key")
			}
			m[ks] = v
		}
		return m, nil
	case 7:
		switch minor {
		case 20:
			return false, nil
		case 21:
			return true, nil
		case 22:
			return nil, nil
		default:
			return nil, errors.New("cbor: unsupported simple value")
		}
	default:
		return nil, errors.New("cbor: unsupported major type")
	}
}

func (d *decoder) uint(minor byte) (uint64, error) {
	switch {
	case minor < 24:
		return uint64(minor), nil
	case minor == 24:
		if d.off+1 > len(d.data) {
			return 0, errCBOR
		}
		v := uint64(d.data[d.off])
		d.off++
		return v, nil
	case minor == 25:
		if d.off+2 > len(d.data) {
			return 0, errCBOR
		}
		v := uint64(binary.BigEndian.Uint16(d.data[d.off:]))
		d.off += 2
		return v, nil
	case minor == 26:
		if d.off+4 > len(d.data) {
			return 0, errCBOR
		}
		v := uint64(binary.BigEndian.Uint32(d.data[d.off:]))
		d.off += 4
		return v, nil
	case minor == 27:
		if d.off+8 > len(d.data) {
			return 0, errCBOR
		}
		v := binary.BigEndian.Uint64(d.data[d.off:])
		d.off += 8
		return v, nil
	default:
		return 0, errCBOR
	}
}
