package main

import (
	"bytes"
	"encoding/json"
	"errors"

	"github.com/manish96170/draqen-api/cmd/internal/boot"
)

// customResourceEvent is the part of a CloudFormation custom-resource event (CDK Provider onEvent) the profile reads. The properties stay raw:
// a Delete never decodes them, so a bad property can never block a stack delete.
type customResourceEvent struct {
	RequestType        string          `json:"RequestType"` // Create, Update or Delete
	PhysicalResourceID string          `json:"PhysicalResourceId"`
	Properties         json.RawMessage `json:"ResourceProperties"`
	// Tick and Due are the EventBridge Scheduler payload of the scheduled owner job (adapters.TickEvent); a custom-resource event has neither.
	Tick  string   `json:"tick"`
	Ticks []string `json:"ticks"` // a list is refused: the migrate profile serves exactly one tick
	Due   string   `json:"due"`
}

type customResourceResult struct {
	PhysicalResourceID string         `json:"PhysicalResourceId"`
	Data               map[string]any `json:"Data"`
}

// flexBool decodes a bool or the strings "true" and "false": CloudFormation stringifies scalar properties. Anything else is an error.
type flexBool bool

func (b *flexBool) UnmarshalJSON(raw []byte) error {
	switch string(raw) {
	case "true", `"true"`:
		*b = true
	case "false", `"false"`:
		*b = false
	default:
		return badEvent("ResourceProperties.Contract must be true or false")
	}
	return nil
}

type properties struct {
	Contract flexBool `json:"Contract"` // also run contract files behind their gate; never set by the expand deploy
}

func badEvent(msg string) error { return &boot.SafeError{Class: "bad-event", Msg: msg} }

// parseProperties reads ResourceProperties strictly: it must be a JSON object, and the properties this profile knows must have valid values
// (CloudFormation adds ServiceToken and others, which are ignored). A missing object is an error: the deploy always sends one.
func parseProperties(raw json.RawMessage) (properties, error) {
	var p properties
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '{' {
		return p, badEvent("ResourceProperties must be a JSON object")
	}
	if err := json.Unmarshal(trimmed, &p); err != nil {
		var se *boot.SafeError
		if errors.As(err, &se) {
			return p, se
		}
		return p, badEvent("ResourceProperties is not valid")
	}
	return p, nil
}
