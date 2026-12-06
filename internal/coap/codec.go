package coap

import (
	"encoding/json"
	"fmt"
	"reflect"

	"github.com/fxamacker/cbor/v2"
	"github.com/plgd-dev/go-coap/v3/message"
)

var cborDecMode cbor.DecMode

func init() {
	var err error
	cborDecMode, err = cbor.DecOptions{
		DefaultMapType: reflect.TypeOf(map[string]any{}),
	}.DecMode()
	if err != nil {
		panic(fmt.Sprintf("coap cbor dec mode: %v", err))
	}
}

// decodeToJSON normalizes an incoming CoAP payload (JSON or CBOR) into JSON bytes
// expected by Platform's ingest methods.
func decodeToJSON(cf message.MediaType, hasCF bool, body []byte) ([]byte, error) {
	if len(body) == 0 {
		return nil, nil
	}
	if hasCF && cf == message.AppCBOR {
		var v any
		if err := cborDecMode.Unmarshal(body, &v); err != nil {
			return nil, fmt.Errorf("invalid cbor: %w", err)
		}
		return json.Marshal(v)
	}
	return body, nil
}

// wantCBOR reports whether the client prefers CBOR in the response.
func wantCBOR(accept message.MediaType, hasAccept bool, reqCF message.MediaType, hasReqCF bool) bool {
	if hasAccept {
		return accept == message.AppCBOR
	}
	return hasReqCF && reqCF == message.AppCBOR
}

// encodeResponse converts canonical JSON bytes into either JSON or CBOR based on
// the client's Accept / Content-Format preference.
func encodeResponse(preferCBOR bool, jsonBody []byte) (message.MediaType, []byte, error) {
	if !preferCBOR {
		return message.AppJSON, jsonBody, nil
	}
	var v any
	if err := json.Unmarshal(jsonBody, &v); err != nil {
		return message.AppJSON, nil, err
	}
	b, err := cbor.Marshal(v)
	if err != nil {
		return message.AppJSON, nil, err
	}
	return message.AppCBOR, b, nil
}
