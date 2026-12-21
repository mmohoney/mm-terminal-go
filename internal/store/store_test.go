package store

import (
	"strings"
	"testing"
)

func TestVolatilePasswordNotSaved(t *testing.T) {
	t.Setenv("TC_APPDATA", t.TempDir())
	Reopen()
	pw := strings.Repeat("q", 9)
	if err := Save(&Session{Login: "u", Password: pw, Volatile: true}); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s == nil || s.Password != "" || s.Login != "u" {
		t.Fatalf("%+v", s)
	}
	if err := Save(&Session{Login: "u", Password: pw}); err != nil {
		t.Fatal(err)
	}
	if s := Load(); s == nil || s.Password != pw {
		t.Fatal("password should be kept when allowed")
	}
}

func TestForgetBlocksLaterSaves(t *testing.T) {
	t.Setenv("TC_APPDATA", t.TempDir())
	Reopen()
	if err := Save(&Session{Login: "u"}); err != nil {
		t.Fatal(err)
	}
	if err := Forget(); err != nil {
		t.Fatal(err)
	}
	if Save(&Session{Login: "late"}) == nil || Load() != nil {
		t.Fatal("a save after sign-out must be refused")
	}
	Reopen()
	if Save(&Session{Login: "again"}) != nil || Load() == nil {
		t.Fatal("saving should work again after a new sign-in")
	}
}
