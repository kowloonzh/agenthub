package herdr

import "encoding/json"

// requestEnvelope is the wire form of a request.
type requestEnvelope struct {
	ID     string          `json:"id"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params,omitempty"`
}

// responseEnvelope is the wire form of a response. Exactly one of Result or
// Error is set.
type responseEnvelope struct {
	ID     string          `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *Error          `json:"error"`
}

// eventEnvelope is the wire form of a subscription event. It has no id.
type eventEnvelope struct {
	Event string          `json:"event"`
	Data  json.RawMessage `json:"data"`
}

// resultType extracts the "type" discriminator from a raw result, used for
// capability checks and targeted decoding.
func resultType(raw json.RawMessage) string {
	var probe struct {
		Type string `json:"type"`
	}
	_ = json.Unmarshal(raw, &probe)
	return probe.Type
}
