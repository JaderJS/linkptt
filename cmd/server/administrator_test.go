package main

import (
	"reflect"
	"testing"
)

func TestParseAdministratorUserIDs(t *testing.T) {
	got := parseAdministratorUserIDs(
		" user-a, user-b;user-a,,user-c ",
	)

	want := []string{"user-a", "user-b", "user-c"}

	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %#v, want %#v", got, want)
	}
}

func TestParseAdministratorUserIDsEmpty(t *testing.T) {
	got := parseAdministratorUserIDs(" , ; ")

	if got == nil {
		t.Fatal("expected a non-nil empty slice")
	}

	if len(got) != 0 {
		t.Fatalf("got %d IDs, want 0", len(got))
	}
}
