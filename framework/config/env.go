// Package config provides environment variable and dotenv configuration binding.
package config

import (
	"fmt"
	"os"
	"reflect"
	"strconv"
	"strings"
	"time"
)

// LoadEnv populates exported struct fields tagged with `env:"VAR,default=VALUE"` from OS env and optional dotenv files.
// Process environment variables take precedence over values read from dotenvFiles.
func LoadEnv(dst any, dotenvFiles ...string) error {
	rv := reflect.ValueOf(dst)
	if rv.Kind() != reflect.Pointer || rv.IsNil() || rv.Elem().Kind() != reflect.Struct {
		return fmt.Errorf("config: LoadEnv expects a non-nil pointer to struct")
	}

	fileEnv := make(map[string]string)
	for _, p := range dotenvFiles {
		if strings.TrimSpace(p) == "" {
			continue
		}
		parseDotEnvFile(p, fileEnv)
	}

	return bindEnvStruct(rv.Elem(), fileEnv)
}

func parseDotEnvFile(path string, out map[string]string) {
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	for _, line := range strings.Split(string(data), "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		if strings.HasPrefix(trimmed, "export ") {
			trimmed = strings.TrimSpace(strings.TrimPrefix(trimmed, "export "))
		}
		parts := strings.SplitN(trimmed, "=", 2)
		if len(parts) != 2 {
			continue
		}
		k := strings.TrimSpace(parts[0])
		v := strings.Trim(strings.TrimSpace(parts[1]), `"'`)
		if k != "" {
			if _, exists := out[k]; !exists {
				out[k] = v
			}
		}
	}
}

func bindEnvStruct(sv reflect.Value, fileEnv map[string]string) error {
	st := sv.Type()
	for i := 0; i < st.NumField(); i++ {
		f := st.Field(i)
		fv := sv.Field(i)
		if !fv.CanSet() {
			continue
		}
		if f.Anonymous && fv.Kind() == reflect.Struct {
			if err := bindEnvStruct(fv, fileEnv); err != nil {
				return err
			}
			continue
		}

		tag := f.Tag.Get("env")
		if tag == "" || tag == "-" {
			continue
		}

		key, defaultVal, hasDefault := parseEnvTag(tag)
		if key == "" {
			continue
		}

		val, ok := os.LookupEnv(key)
		if !ok {
			if fval, exists := fileEnv[key]; exists {
				val, ok = fval, true
			} else if hasDefault {
				val, ok = defaultVal, true
			}
		}
		if !ok {
			continue
		}

		if err := setFieldFromString(fv, key, val); err != nil {
			return err
		}
	}
	return nil
}

func parseEnvTag(tag string) (key, defVal string, hasDef bool) {
	parts := strings.Split(tag, ",")
	key = strings.TrimSpace(parts[0])
	for _, opt := range parts[1:] {
		opt = strings.TrimSpace(opt)
		if strings.HasPrefix(opt, "default=") {
			return key, strings.TrimPrefix(opt, "default="), true
		}
	}
	return key, "", false
}

func setFieldFromString(fv reflect.Value, key, raw string) error {
	if fv.Type() == reflect.TypeOf(time.Duration(0)) {
		d, err := time.ParseDuration(raw)
		if err != nil {
			return fmt.Errorf("config: invalid duration for %s (%q): %w", key, raw, err)
		}
		fv.SetInt(int64(d))
		return nil
	}

	switch fv.Kind() {
	case reflect.String:
		fv.SetString(raw)
	case reflect.Int, reflect.Int64:
		v, err := strconv.ParseInt(raw, 10, fv.Type().Bits())
		if err != nil {
			return fmt.Errorf("config: invalid integer for %s (%q): %w", key, raw, err)
		}
		fv.SetInt(v)
	case reflect.Uint, reflect.Uint64:
		v, err := strconv.ParseUint(raw, 10, fv.Type().Bits())
		if err != nil {
			return fmt.Errorf("config: invalid unsigned integer for %s (%q): %w", key, raw, err)
		}
		fv.SetUint(v)
	case reflect.Float64:
		v, err := strconv.ParseFloat(raw, 64)
		if err != nil {
			return fmt.Errorf("config: invalid float for %s (%q): %w", key, raw, err)
		}
		fv.SetFloat(v)
	case reflect.Bool:
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return fmt.Errorf("config: invalid bool for %s (%q): %w", key, raw, err)
		}
		fv.SetBool(v)
	default:
		return fmt.Errorf("config: unsupported env field type %s for %s", fv.Type(), key)
	}
	return nil
}
