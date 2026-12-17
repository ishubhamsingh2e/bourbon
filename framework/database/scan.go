package database

import (
	"database/sql"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"sync"
	"time"
	"unicode"
)

var (
	scannerType = reflect.TypeFor[sql.Scanner]()
	timeType    = reflect.TypeFor[time.Time]()
	fieldCache  sync.Map // reflect.Type -> map[string][]int
)

// RowScanner scans sequential *sql.Rows into Go structs, maps, or scalar pointers.
type RowScanner struct {
	rows *sql.Rows
	cols []string
}

// NewRowScanner creates a RowScanner for rows without taking ownership of closing rows.
func NewRowScanner(rows *sql.Rows) *RowScanner {
	return &RowScanner{rows: rows}
}

// Scan scans the current row from rows into dst, which must be a non-nil pointer.
func (s *RowScanner) Scan(dst any) error {
	if s == nil || s.rows == nil {
		return errors.New("database: rows cannot be nil")
	}
	if s.cols == nil {
		cols, err := s.rows.Columns()
		if err != nil {
			return err
		}
		s.cols = cols
	}
	return scanRow(s.rows, s.cols, dst)
}

// ScanAll scans all remaining rows into dst (a pointer to a slice) and closes rows.
func ScanAll(dst any, rows *sql.Rows) error {
	if rows == nil {
		return errors.New("database: rows cannot be nil")
	}
	defer func() { _ = rows.Close() }()

	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("database: dst must be a non-nil pointer to a slice")
	}
	sliceVal := rv.Elem()
	if sliceVal.Kind() != reflect.Slice {
		return errors.New("database: dst must be a pointer to a slice")
	}

	cols, err := rows.Columns()
	if err != nil {
		return err
	}

	elemType := sliceVal.Type().Elem()
	isPtr := elemType.Kind() == reflect.Pointer
	baseType := elemType
	if isPtr {
		baseType = elemType.Elem()
	}

	for rows.Next() {
		elemPtr := reflect.New(baseType)
		if err := scanRow(rows, cols, elemPtr.Interface()); err != nil {
			return err
		}
		if isPtr {
			sliceVal.Set(reflect.Append(sliceVal, elemPtr))
		} else {
			sliceVal.Set(reflect.Append(sliceVal, elemPtr.Elem()))
		}
	}
	return rows.Err()
}

// ScanOne scans the first row into dst (a non-nil pointer) and closes rows.
// Returns sql.ErrNoRows if no row is present.
func ScanOne(dst any, rows *sql.Rows) error {
	if rows == nil {
		return errors.New("database: rows cannot be nil")
	}
	defer func() { _ = rows.Close() }()

	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return sql.ErrNoRows
	}

	cols, err := rows.Columns()
	if err != nil {
		return err
	}
	if err := scanRow(rows, cols, dst); err != nil {
		return err
	}
	return rows.Err()
}

func scanRow(rows *sql.Rows, cols []string, dst any) error {
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return errors.New("database: scan destination must be a non-nil pointer")
	}

	elem := rv.Elem()
	elemType := elem.Type()

	if isScalarDestination(rv.Type(), elemType) {
		if len(cols) == 0 {
			return errors.New("database: no columns returned")
		}
		targets := make([]any, len(cols))
		targets[0] = dst
		for i := 1; i < len(cols); i++ {
			var discard any
			targets[i] = &discard
		}
		return rows.Scan(targets...)
	}

	if elem.Kind() == reflect.Map && elemType.Key().Kind() == reflect.String {
		if elem.IsNil() {
			elem.Set(reflect.MakeMap(elemType))
		}
		holders := make([]any, len(cols))
		targets := make([]any, len(cols))
		for i := range cols {
			targets[i] = &holders[i]
		}
		if err := rows.Scan(targets...); err != nil {
			return err
		}
		valType := elemType.Elem()
		for i, col := range cols {
			v := reflect.ValueOf(holders[i])
			if !v.IsValid() {
				elem.SetMapIndex(reflect.ValueOf(col), reflect.Zero(valType))
				continue
			}
			if v.Type().AssignableTo(valType) {
				elem.SetMapIndex(reflect.ValueOf(col), v)
			}
		}
		return nil
	}

	if elem.Kind() != reflect.Struct {
		return fmt.Errorf("database: unsupported scan destination %s", elemType)
	}

	fields := getStructFields(elemType)
	targets := make([]any, len(cols))
	for i, col := range cols {
		if idx, ok := lookupFieldIndex(fields, col); ok {
			targets[i] = fieldAddrByIndex(elem, idx)
		} else {
			var discard any
			targets[i] = &discard
		}
	}
	return rows.Scan(targets...)
}

func isScalarDestination(ptrType, elemType reflect.Type) bool {
	if ptrType.Implements(scannerType) || elemType == timeType {
		return true
	}
	return elemType.Kind() != reflect.Struct && elemType.Kind() != reflect.Map
}

func fieldAddrByIndex(v reflect.Value, idx []int) any {
	curr := v
	for _, i := range idx {
		if curr.Kind() == reflect.Pointer {
			if curr.IsNil() {
				curr.Set(reflect.New(curr.Type().Elem()))
			}
			curr = curr.Elem()
		}
		curr = curr.Field(i)
	}
	return curr.Addr().Interface()
}

func lookupFieldIndex(fields map[string][]int, col string) ([]int, bool) {
	if idx, ok := fields[col]; ok {
		return idx, true
	}
	idx, ok := fields[strings.ToLower(col)]
	return idx, ok
}

func getStructFields(t reflect.Type) map[string][]int {
	if cached, ok := fieldCache.Load(t); ok {
		return cached.(map[string][]int)
	}
	m := make(map[string][]int)
	buildStructFields(t, nil, m)
	fieldCache.Store(t, m)
	return m
}

func buildStructFields(t reflect.Type, prefix []int, out map[string][]int) {
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if !f.IsExported() && !f.Anonymous {
			continue
		}
		tag := f.Tag.Get("db")
		if tag == "-" {
			continue
		}
		colName, _, _ := strings.Cut(tag, ",")

		idx := make([]int, len(prefix)+1)
		copy(idx, prefix)
		idx[len(prefix)] = i

		ft := f.Type
		if ft.Kind() == reflect.Pointer {
			ft = ft.Elem()
		}

		if f.Anonymous && colName == "" && ft.Kind() == reflect.Struct && ft != timeType && !reflect.PointerTo(ft).Implements(scannerType) {
			buildStructFields(ft, idx, out)
			continue
		}

		if colName != "" {
			if _, exists := out[colName]; !exists {
				out[colName] = idx
			}
			lower := strings.ToLower(colName)
			if _, exists := out[lower]; !exists {
				out[lower] = idx
			}
			continue
		}

		snake := toSnakeCase(f.Name)
		if _, exists := out[snake]; !exists {
			out[snake] = idx
		}
		lower := strings.ToLower(f.Name)
		if _, exists := out[lower]; !exists {
			out[lower] = idx
		}
	}
}

func toSnakeCase(s string) string {
	var b strings.Builder
	runes := []rune(s)
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 && (unicode.IsLower(runes[i-1]) || (i+1 < len(runes) && unicode.IsLower(runes[i+1]))) {
				b.WriteByte('_')
			}
			b.WriteRune(unicode.ToLower(r))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}
