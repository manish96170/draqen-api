package fields

import (
	"bytes"
	"encoding/json"
	"regexp"

	"github.com/google/uuid"
)

// Bounds of type_config (RULE-42; 03 3.9). The document is small and every list is capped, so a definition never grows without limit.
const (
	MaxTypeConfigBytes = 8192
	maxTextLength      = 10000
	defaultTextLength  = 255
	maxRegexLen        = 200
	maxUnitLen         = 16
	maxNumberAbs       = 1e15
	maxPrecision       = 6
	maxRoleGroupIDs    = 50
	dateLayout         = "2006-01-02"
)

// LaunchTypes are the field types of the launch tier (F06b section 1); the other types of the column check are later tiers.
var LaunchTypes = map[string]bool{"text": true, "number": true, "date": true, "checkbox": true, "select": true, "user": true}

// TextConfig, NumberConfig, DateConfig and UserConfig are the blocks of type_config (03 3.9). Only the block that matches the type is present.
type TextConfig struct {
	Multiline bool    `json:"multiline"`
	MaxLength int     `json:"max_length"`
	Regex     *string `json:"regex"`
}

type NumberConfig struct {
	Min       *float64 `json:"min"`
	Max       *float64 `json:"max"`
	Precision int      `json:"precision"`
	Unit      *string  `json:"unit"`
}

type DateConfig struct {
	Min      *string `json:"min"`
	Max      *string `json:"max"`
	WithTime bool    `json:"with_time"`
}

type UserConfig struct {
	AllowedRoleIDs  []uuid.UUID `json:"allowed_role_ids"`
	AllowedGroupIDs []uuid.UUID `json:"allowed_group_ids"`
	AllowCustomers  bool        `json:"allow_customers"`
}

// Config is the parsed type_config of one field.
type Config struct {
	Text   *TextConfig
	Number *NumberConfig
	Date   *DateConfig
	User   *UserConfig
	re     *regexp.Regexp
}

type wireConfig struct {
	V      *int          `json:"v"`
	Text   *TextConfig   `json:"text"`
	Number *NumberConfig `json:"number"`
	Date   *DateConfig   `json:"date"`
	User   *UserConfig   `json:"user"`
}

func tcErr(path, code, msg string) error { return invalid("type_config"+path, code, msg) }

// ParseTypeConfig validates raw for type typ and returns the parsed blocks and the canonical document that is stored. An absent or empty
// document means the defaults of the type. Unknown keys, a block of another type, an oversized document and values out of bounds are 422.
func ParseTypeConfig(typ string, raw json.RawMessage) (Config, json.RawMessage, error) {
	if !LaunchTypes[typ] {
		return Config{}, nil, invalid("type", "invalid_enum", "This field type is not available yet.")
	}
	if len(raw) > MaxTypeConfigBytes {
		return Config{}, nil, tcErr("", "too_large", "type_config is too large.")
	}
	var w wireConfig
	if t := bytes.TrimSpace(raw); len(t) > 0 && !bytes.Equal(t, []byte("null")) {
		dec := json.NewDecoder(bytes.NewReader(t))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&w); err != nil {
			return Config{}, nil, tcErr("", "invalid", "type_config is not valid for this field type.")
		}
		if _, err := dec.Token(); err == nil {
			return Config{}, nil, tcErr("", "invalid", "type_config holds more than one value.")
		}
	}
	if w.V != nil && *w.V != 1 {
		return Config{}, nil, tcErr(".v", "invalid", "Unsupported type_config version.")
	}
	return build(typ, w)
}

func build(typ string, w wireConfig) (Config, json.RawMessage, error) {
	var c Config
	out := map[string]any{"v": 1}
	for name, present := range map[string]bool{"text": w.Text != nil, "number": w.Number != nil, "date": w.Date != nil, "user": w.User != nil} {
		if present && name != typ {
			return c, nil, tcErr("."+name, "invalid", "This block does not belong to the field type.")
		}
	}
	var err error
	switch typ {
	case "text":
		c.Text, c.re, err = checkText(w.Text)
		out["text"] = c.Text
	case "number":
		c.Number, err = checkNumber(w.Number)
		out["number"] = c.Number
	case "date":
		c.Date, err = checkDate(w.Date)
		out["date"] = c.Date
	case "user":
		c.User, err = checkUser(w.User)
		out["user"] = c.User
	}
	if err != nil {
		return c, nil, err
	}
	b, err := json.Marshal(out)
	return c, b, err
}
