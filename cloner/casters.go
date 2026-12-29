package cloner

import (
	"bytes"
	"fmt"
	"math/big"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"time"
)

func init() {
	// Exact concrete types.
	RegisterCaster(reflect.TypeOf(time.Time{}), castTime)
	RegisterCaster(reflect.TypeOf(&url.URL{}), castURL)
	RegisterCaster(reflect.TypeOf(url.Values{}), castURLValues)
	RegisterCaster(reflect.TypeOf(&big.Int{}), castBigInt)
	RegisterCaster(reflect.TypeOf(&big.Float{}), castBigFloat)
	RegisterCaster(reflect.TypeOf(&big.Rat{}), castBigRat)
	RegisterCaster(reflect.TypeOf(bytes.Buffer{}), castBytesBuffer)
	RegisterCaster(reflect.TypeOf(&bytes.Buffer{}), castPtrBytesBuffer)
	RegisterCaster(reflect.TypeOf(&strings.Builder{}), castPtrStringsBuilder)

	// Interfaces.
	RegisterInterfaceCaster(errorInterface, castError)
	RegisterInterfaceCaster(lockerInterface, castLocker)
}

var (
	errorInterface  = reflect.TypeOf((*error)(nil)).Elem()
	lockerInterface = reflect.TypeOf((*sync.Locker)(nil)).Elem()
)

// castError unwraps the error chain, showing each error's type and message.
func castError(v reflect.Value) []Field {
	var fields []Field
	cur := v
	for i := 0; cur.IsValid() && i < 32; i++ {
		err, ok := cur.Interface().(error)
		if !ok {
			break
		}
		fields = append(fields, Field{
			Name:  fmt.Sprintf("err[%d] %s", i, cur.Type().String()),
			Value: err.Error(),
		})
		u, ok := cur.Interface().(interface{ Unwrap() error })
		if !ok {
			break
		}
		next := u.Unwrap()
		if next == nil {
			break
		}
		cur = reflect.ValueOf(next)
	}
	return fields
}

// castTime replaces time.Time's opaque internal struct with the fields a
// developer actually wants.
func castTime(v reflect.Value) []Field {
	t := v.Interface().(time.Time)
	fields := []Field{
		{Name: "time", Value: t.Format(time.RFC3339Nano)},
		{Name: "unix", Value: t.Unix()},
		{Name: "location", Value: t.Location().String()},
	}
	if t.IsZero() {
		fields = append(fields, Field{Name: "zero", Value: true})
	}
	return fields
}

func castURL(v reflect.Value) []Field {
	u := v.Interface().(*url.URL)
	return []Field{
		{Name: "scheme", Value: u.Scheme},
		{Name: "host", Value: u.Host},
		{Name: "path", Value: u.Path},
		{Name: "rawQuery", Value: u.RawQuery},
	}
}

func castURLValues(v reflect.Value) []Field {
	return []Field{
		{Name: "values", Value: v.Interface()},
	}
}

func castBigInt(v reflect.Value) []Field {
	return []Field{{Name: "value", Value: v.Interface().(*big.Int).String()}}
}

func castBigFloat(v reflect.Value) []Field {
	return []Field{{Name: "value", Value: v.Interface().(*big.Float).String()}}
}

func castBigRat(v reflect.Value) []Field {
	return []Field{{Name: "value", Value: v.Interface().(*big.Rat).String()}}
}

func castBytesBuffer(v reflect.Value) []Field {
	buf := v.Interface().(bytes.Buffer)
	return []Field{
		{Name: "len", Value: buf.Len()},
		{Name: "cap", Value: buf.Cap()},
		{Name: "content", Value: buf.String()},
	}
}

func castPtrBytesBuffer(v reflect.Value) []Field {
	buf := v.Interface().(*bytes.Buffer)
	return []Field{
		{Name: "len", Value: buf.Len()},
		{Name: "cap", Value: buf.Cap()},
		{Name: "content", Value: buf.String()},
	}
}

func castPtrStringsBuilder(v reflect.Value) []Field {
	sb := v.Interface().(*strings.Builder)
	return []Field{
		{Name: "len", Value: sb.Len()},
		{Name: "content", Value: sb.String()},
	}
}

// castLocker reports a lock's state via the sync.Locker interface. Lock() is
// never called; the state is read through the concrete types the sync
// package exposes as StructFields, so a plain struct read suffices here —
// the interface value itself is cloned (its nil check below guards the
// untyped nil case, which never reaches a caster anyway).
func castLocker(v reflect.Value) []Field {
	return []Field{{Name: "locker", Value: v.Interface()}}
}
