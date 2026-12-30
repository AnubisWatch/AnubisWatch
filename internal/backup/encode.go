package backup

import (
	"bufio"
	"encoding/json"
	"io"
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/AnubisWatch/anubiswatch/internal/core"
)

// encodeBackup writes exactly what json.Marshal(b) returns, or with indent
// what json.MarshalIndent(b, "", "  ") returns, but holds only one check
// result or record of it in memory at a time. Checksums and signatures cover
// these bytes, so they must never differ from encoding/json's.
func encodeBackup(w io.Writer, b *Backup, indent bool) error {
	buffered := bufio.NewWriterSize(w, 64<<10)
	e := &backupEncoder{w: buffered, indent: indent}
	e.value(reflect.ValueOf(*b), 0)
	if e.err != nil {
		return e.err
	}
	return buffered.Flush()
}

type backupEncoder struct {
	w      *bufio.Writer
	indent bool
	err    error
}

func (e *backupEncoder) value(v reflect.Value, depth int) {
	switch data := v.Interface().(type) {
	case Backup, BackupData:
		first := true
		for i := range v.NumField() {
			name, options, _ := strings.Cut(v.Type().Field(i).Tag.Get("json"), ",")
			field := v.Field(i)
			if options == "omitempty" && isEmpty(field) {
				continue
			}
			e.member(name, field, depth, first, '{')
			first = false
		}
		e.end('}', depth)
	case []*core.Judgment:
		if len(data) == 0 {
			e.marshal(data, depth)
			return
		}
		for i, judgment := range data {
			e.next(depth, i == 0, '[')
			e.marshal(judgment, depth+1)
		}
		e.end(']', depth)
	case map[string][]byte:
		if len(data) == 0 {
			e.marshal(data, depth)
			return
		}
		for i, key := range slices.Sorted(maps.Keys(data)) {
			e.member(key, reflect.ValueOf(data[key]), depth, i == 0, '{')
		}
		e.end('}', depth)
	default:
		e.marshal(data, depth)
	}
}

func isEmpty(v reflect.Value) bool {
	switch v.Kind() {
	case reflect.Slice, reflect.Map, reflect.String:
		return v.Len() == 0
	}
	return false
}

// member writes one name and its value.
func (e *backupEncoder) member(name string, v reflect.Value, depth int, first bool, open byte) {
	e.next(depth, first, open)
	e.marshal(name, 0)
	e.write([]byte{':'})
	if e.indent {
		e.write([]byte{' '})
	}
	e.value(v, depth+1)
}

// next starts another element of a list or object.
func (e *backupEncoder) next(depth int, first bool, open byte) {
	if first {
		e.write([]byte{open})
	} else {
		e.write([]byte{','})
	}
	e.newline(depth + 1)
}

func (e *backupEncoder) end(closing byte, depth int) {
	e.newline(depth)
	e.write([]byte{closing})
}

func (e *backupEncoder) newline(depth int) {
	if e.indent {
		e.write([]byte("\n" + strings.Repeat("  ", depth)))
	}
}

func (e *backupEncoder) marshal(v any, depth int) {
	if e.err != nil {
		return
	}
	var raw []byte
	if e.indent {
		raw, e.err = json.MarshalIndent(v, strings.Repeat("  ", depth), "  ")
	} else {
		raw, e.err = json.Marshal(v)
	}
	e.write(raw)
}

func (e *backupEncoder) write(p []byte) {
	if e.err == nil {
		_, e.err = e.w.Write(p)
	}
}
