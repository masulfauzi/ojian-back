package database

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
)

// JSON memetakan kolom jsonb ke json.RawMessage. Nilai kosong disimpan sebagai NULL.
type JSON json.RawMessage

func (j JSON) Value() (driver.Value, error) {
	if len(j) == 0 {
		return nil, nil
	}
	return string(j), nil
}

func (j *JSON) Scan(v any) error {
	switch x := v.(type) {
	case nil:
		*j = nil
	case []byte:
		*j = append(JSON(nil), x...)
	case string:
		*j = JSON(x)
	default:
		return fmt.Errorf("database.JSON: tipe %T tidak didukung", v)
	}
	return nil
}

// MarshalJSON mengirim isi apa adanya (sudah berupa JSON).
func (j JSON) MarshalJSON() ([]byte, error) {
	if len(j) == 0 {
		return []byte("null"), nil
	}
	return j, nil
}

func (j *JSON) UnmarshalJSON(b []byte) error {
	*j = append(JSON(nil), b...)
	return nil
}

// Raw mengembalikan isi sebagai json.RawMessage.
func (j JSON) Raw() json.RawMessage { return json.RawMessage(j) }

// StringArray memetakan kolom text[] PostgreSQL.
type StringArray []string

func (a StringArray) Value() (driver.Value, error) {
	if a == nil {
		return "{}", nil
	}
	parts := make([]string, len(a))
	for i, s := range a {
		s = strings.ReplaceAll(s, `\`, `\\`)
		s = strings.ReplaceAll(s, `"`, `\"`)
		parts[i] = `"` + s + `"`
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

func (a *StringArray) Scan(v any) error {
	var s string
	switch x := v.(type) {
	case nil:
		*a = StringArray{}
		return nil
	case []byte:
		s = string(x)
	case string:
		s = x
	default:
		return fmt.Errorf("database.StringArray: tipe %T tidak didukung", v)
	}
	parsed, err := parseTextArray(s)
	if err != nil {
		return err
	}
	*a = parsed
	return nil
}

// parseTextArray mem-parsing literal array satu dimensi PostgreSQL, mis. {a,"b c","d\"e"}.
func parseTextArray(s string) (StringArray, error) {
	if len(s) < 2 || s[0] != '{' || s[len(s)-1] != '}' {
		return nil, fmt.Errorf("literal array tidak valid: %q", s)
	}
	body := s[1 : len(s)-1]
	out := StringArray{}
	if body == "" {
		return out, nil
	}
	var cur strings.Builder
	inQuotes, quoted := false, false
	for i := 0; i < len(body); i++ {
		c := body[i]
		switch {
		case inQuotes && c == '\\' && i+1 < len(body):
			i++
			cur.WriteByte(body[i])
		case c == '"':
			inQuotes = !inQuotes
			quoted = true
		case c == ',' && !inQuotes:
			out = append(out, element(cur.String(), quoted))
			cur.Reset()
			quoted = false
		default:
			cur.WriteByte(c)
		}
	}
	out = append(out, element(cur.String(), quoted))
	return out, nil
}

func element(s string, quoted bool) string {
	if !quoted && s == "NULL" {
		return ""
	}
	return s
}
