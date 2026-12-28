package main

import (
	r "github.com/portpowered/go-roborock/pkg/roborock"
	"testing"
)

func TestResolveCountry(t *testing.T) {
	il := r.LoginContext{CountryCode: "972"}
	if e := completeCountry(&il, ""); e != nil || il.Country != "IL" {
		t.Fatalf("missing country with Israeli calling code not fixed: %v %s", e, il.Country)
	}
	de := r.LoginContext{CountryCode: "49", Country: "DE"}
	if e := completeCountry(&de, "IL"); e != nil || de.Country != "DE" {
		t.Fatal("overrode vendor country")
	}
	missing := r.LoginContext{CountryCode: "1"}
	if completeCountry(&missing, "") == nil {
		t.Fatal("guessed ambiguous country")
	}
	if e := completeCountry(&missing, "ca"); e != nil || missing.Country != "CA" {
		t.Fatal("explicit country failed")
	}
}
