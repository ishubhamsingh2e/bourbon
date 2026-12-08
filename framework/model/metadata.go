package model

import (
	"reflect"
	"strings"
	"sync"
	"unicode"
)

// FieldMeta describes metadata about a single model struct field.
type FieldMeta struct {
	Name       string
	Type       reflect.Type
	Column     string
	PrimaryKey bool
	Nullable   bool
	HasDefault bool
}

// RelationMeta describes a declarative ORM association parsed from a `model:` struct tag.
type RelationMeta struct {
	FieldName  string
	FieldType  reflect.Type
	ElemType   reflect.Type
	Kind       string // "belongs_to", "has_one", "has_many", "many_to_many"
	PivotTable string
	ForeignKey string
	RelatedKey string
	References string
	IsSlice    bool
}

// ModelMeta provides structural, column, and relation metadata for a domain model.
type ModelMeta struct {
	Name          string
	TableName     string
	Fields        []FieldMeta
	Relations     []RelationMeta
	PrimaryCol    string
	SoftDeleteCol string
}

var metaCache sync.Map // map[reflect.Type]*ModelMeta

// Inspect extracts cached structural, column, and relation metadata from a model struct or pointer.
func Inspect(v any) *ModelMeta {
	if v == nil {
		return nil
	}

	typ := reflect.TypeOf(v)
	if typ.Kind() == reflect.Pointer {
		typ = typ.Elem()
	}
	if typ.Kind() != reflect.Struct {
		return nil
	}

	if cached, ok := metaCache.Load(typ); ok {
		return cached.(*ModelMeta)
	}

	meta := &ModelMeta{
		Name:      typ.Name(),
		Fields:    make([]FieldMeta, 0),
		Relations: make([]RelationMeta, 0),
	}

	if m, ok := reflect.Zero(typ).Interface().(Model); ok && m.TableName() != "" {
		meta.TableName = m.TableName()
	} else if m, ok := reflect.New(typ).Interface().(Model); ok && m.TableName() != "" {
		meta.TableName = m.TableName()
	} else {
		meta.TableName = toSnakeCase(typ.Name()) + "s"
	}

	inspectStructFields(typ, meta)

	for _, f := range meta.Fields {
		if f.PrimaryKey {
			meta.PrimaryCol = f.Column
			break
		}
	}
	if meta.PrimaryCol == "" && len(meta.Fields) > 0 {
		meta.PrimaryCol = meta.Fields[0].Column
	}

	for i := range meta.Relations {
		r := &meta.Relations[i]
		if r.References == "" {
			if meta.PrimaryCol != "" {
				r.References = meta.PrimaryCol
			} else {
				r.References = "id"
			}
		}
	}

	metaCache.Store(typ, meta)
	return meta
}

func inspectStructFields(typ reflect.Type, meta *ModelMeta) {
	for i := 0; i < typ.NumField(); i++ {
		field := typ.Field(i)
		if !field.IsExported() {
			continue
		}

		if field.Anonymous && field.Type.Kind() == reflect.Struct {
			inspectStructFields(field.Type, meta)
			continue
		}

		if relTag := field.Tag.Get("model"); relTag != "" {
			if rel, ok := parseRelationTag(meta.Name, field, relTag); ok {
				meta.Relations = append(meta.Relations, rel)
			}
			continue
		}

		dbTag := field.Tag.Get("db")
		if dbTag == "-" {
			continue
		}

		colName := toSnakeCase(field.Name)
		isPrimary := false
		isNullable := field.Type.Kind() == reflect.Pointer
		hasDefault := false
		isSoftDelete := false

		if dbTag != "" {
			parts := strings.Split(dbTag, ",")
			if parts[0] != "" {
				colName = parts[0]
			}
			for _, opt := range parts[1:] {
				switch opt {
				case "primary", "pk":
					isPrimary = true
				case "default":
					hasDefault = true
				case "soft_delete":
					isSoftDelete = true
				}
			}
		}

		if strings.EqualFold(field.Name, "id") || strings.EqualFold(colName, "id") {
			isPrimary = true
		}
		if isSoftDelete || colName == "deleted_at" {
			meta.SoftDeleteCol = colName
		}

		meta.Fields = append(meta.Fields, FieldMeta{
			Name:       field.Name,
			Type:       field.Type,
			Column:     colName,
			PrimaryKey: isPrimary,
			Nullable:   isNullable,
			HasDefault: hasDefault,
		})
	}
}

func toSnakeCase(s string) string {
	if s == "ID" {
		return "id"
	}
	var res []rune
	runes := []rune(s)
	for i, r := range runes {
		if unicode.IsUpper(r) {
			if i > 0 {
				prev := runes[i-1]
				nextIsLower := i+1 < len(runes) && unicode.IsLower(runes[i+1])
				if unicode.IsLower(prev) || (unicode.IsUpper(prev) && nextIsLower) {
					res = append(res, '_')
				}
			}
			res = append(res, unicode.ToLower(r))
		} else {
			res = append(res, r)
		}
	}
	return string(res)
}

func parseRelationTag(ownerName string, field reflect.StructField, tag string) (RelationMeta, bool) {
	parts := strings.Split(tag, ",")
	kind := strings.TrimSpace(parts[0])
	if kind != "belongs_to" && kind != "has_one" && kind != "has_many" && kind != "many_to_many" {
		return RelationMeta{}, false
	}

	elem := field.Type
	isSlice := elem.Kind() == reflect.Slice
	if isSlice {
		elem = elem.Elem()
	}
	if elem.Kind() == reflect.Pointer {
		elem = elem.Elem()
	}

	rel := RelationMeta{
		FieldName: field.Name,
		FieldType: field.Type,
		ElemType:  elem,
		Kind:      kind,
		IsSlice:   isSlice,
	}

	for _, opt := range parts[1:] {
		opt = strings.TrimSpace(opt)
		switch {
		case strings.HasPrefix(opt, "fk="):
			rel.ForeignKey = strings.TrimSpace(strings.TrimPrefix(opt, "fk="))
		case strings.HasPrefix(opt, "rk="):
			rel.RelatedKey = strings.TrimSpace(strings.TrimPrefix(opt, "rk="))
		case strings.HasPrefix(opt, "pivot="):
			rel.PivotTable = strings.TrimSpace(strings.TrimPrefix(opt, "pivot="))
		case strings.HasPrefix(opt, "ref="):
			rel.References = strings.TrimSpace(strings.TrimPrefix(opt, "ref="))
		}
	}

	if rel.ForeignKey == "" {
		if kind == "belongs_to" {
			rel.ForeignKey = toSnakeCase(field.Name) + "_id"
		} else {
			rel.ForeignKey = toSnakeCase(ownerName) + "_id"
		}
	}
	if kind == "many_to_many" {
		if rel.RelatedKey == "" {
			rel.RelatedKey = toSnakeCase(elem.Name()) + "_id"
		}
		if rel.PivotTable == "" {
			a := toSnakeCase(ownerName)
			b := toSnakeCase(elem.Name())
			if a <= b {
				rel.PivotTable = a + "_" + b + "s"
			} else {
				rel.PivotTable = b + "_" + a + "s"
			}
		}
	}
	return rel, true
}
