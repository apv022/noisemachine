package model

import (
	"reflect"
	"sync"
)

// DeepCopy returns a copy of v that shares no memory with it. It handles plain
// data (structs, pointers, slices, maps, scalars), which is all the project
// format uses. Slices of struct pointers get one backing array, so a song with
// thousands of notes costs a few hundred allocations.
func DeepCopy[T any](v T) T {
	src := reflect.ValueOf(&v).Elem()
	own(src)
	return v
}

var refCache sync.Map // reflect.Type -> bool

// hasRefs reports whether a type holds pointers, slices or maps.
func hasRefs(t reflect.Type) bool {
	if v, ok := refCache.Load(t); ok {
		return v.(bool)
	}
	r := false
	switch t.Kind() {
	case reflect.Pointer, reflect.Slice, reflect.Map, reflect.Interface:
		r = true
	case reflect.Array:
		r = hasRefs(t.Elem())
	case reflect.Struct:
		for i := 0; i < t.NumField() && !r; i++ {
			r = hasRefs(t.Field(i).Type)
		}
	}
	refCache.Store(t, r)
	return r
}

var refFields sync.Map // reflect.Type -> []int

func refFieldsOf(t reflect.Type) []int {
	if v, ok := refFields.Load(t); ok {
		return v.([]int)
	}
	var out []int
	for i := 0; i < t.NumField(); i++ {
		if hasRefs(t.Field(i).Type) {
			out = append(out, i)
		}
	}
	refFields.Store(t, out)
	return out
}

// own replaces everything v refers to with a private copy.
func own(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for _, i := range refFieldsOf(v.Type()) {
			own(v.Field(i))
		}
	case reflect.Pointer:
		if v.IsNil() {
			return
		}
		n := reflect.New(v.Type().Elem())
		n.Elem().Set(v.Elem())
		if hasRefs(v.Type().Elem()) {
			own(n.Elem())
		}
		v.Set(n)
	case reflect.Array:
		if hasRefs(v.Type().Elem()) {
			for i := 0; i < v.Len(); i++ {
				own(v.Index(i))
			}
		}
	case reflect.Slice:
		if v.IsNil() {
			return
		}
		n, et := v.Len(), v.Type().Elem()
		out := reflect.MakeSlice(v.Type(), n, n)
		if et.Kind() == reflect.Pointer && et.Elem().Kind() == reflect.Struct {
			back := reflect.MakeSlice(reflect.SliceOf(et.Elem()), n, n)
			refs := hasRefs(et.Elem())
			for i := 0; i < n; i++ {
				src := v.Index(i)
				if src.IsNil() {
					continue
				}
				dst := back.Index(i)
				dst.Set(src.Elem())
				if refs {
					own(dst)
				}
				out.Index(i).Set(dst.Addr())
			}
		} else {
			reflect.Copy(out, v)
			if hasRefs(et) {
				for i := 0; i < n; i++ {
					own(out.Index(i))
				}
			}
		}
		v.Set(out)
	case reflect.Map:
		if v.IsNil() {
			return
		}
		out := reflect.MakeMapWithSize(v.Type(), v.Len())
		refs := hasRefs(v.Type().Elem())
		for it := v.MapRange(); it.Next(); {
			x := it.Value()
			if refs {
				c := reflect.New(x.Type()).Elem()
				c.Set(x)
				own(c)
				x = c
			}
			out.SetMapIndex(it.Key(), x)
		}
		v.Set(out)
	case reflect.Interface:
		if v.IsNil() {
			return
		}
		c := reflect.New(v.Elem().Type()).Elem()
		c.Set(v.Elem())
		own(c)
		v.Set(c)
	}
}
