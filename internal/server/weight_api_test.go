package server

import (
	"encoding/json"
	"testing"
)

func TestPatchWeightDistinguishesOmittedValueAndNull(t *testing.T) {
	var omitted PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"title":"unchanged"}`), &omitted); err != nil {
		t.Fatal(err)
	}
	if omitted.Weight.Set {
		t.Fatal("omitted weight must not be treated as a patch")
	}

	var cleared PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"weight":null}`), &cleared); err != nil {
		t.Fatal(err)
	}
	if !cleared.Weight.Set || cleared.Weight.Value != nil {
		t.Fatalf("clear weight=%#v", cleared.Weight)
	}

	var set PatchWorkItemRequest
	if err := json.Unmarshal([]byte(`{"weight":5}`), &set); err != nil {
		t.Fatal(err)
	}
	if !set.Weight.Set || set.Weight.Value == nil || *set.Weight.Value != 5 {
		t.Fatalf("set weight=%#v", set.Weight)
	}
}
