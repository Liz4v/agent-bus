package protocol

import (
	"reflect"
	"strings"
	"testing"
)

func TestSameBuild(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"v0.1.0", "v0.1.0", true},
		{"v0.1.0+dev.abc1234", "v0.1.0+dev.abc1234", true},
		{"dev", "dev", false},
		{"", "", false},
		{"x.dirty", "x.dirty", false},
		{"abc-dirty", "abc-dirty", false},
		{"v0.1.0", "v0.1.1", false},
		{"v0.1.0", "", false},
	}
	for _, c := range cases {
		if got := SameBuild(c.a, c.b); got != c.want {
			t.Errorf("SameBuild(%q,%q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

func TestValidVersion(t *testing.T) {
	cases := []struct {
		v    string
		want bool
	}{
		{"", true},
		{"v0.1.0", true},
		{strings.Repeat("a", 64), true},
		{strings.Repeat("a", 65), false},
		{"a b", false},
		{"a\x01b", false},
		{"a\x7fb", false},
		{"é", false},
	}
	for _, c := range cases {
		if got := ValidVersion(c.v); got != c.want {
			t.Errorf("ValidVersion(%q) = %v, want %v", c.v, got, c.want)
		}
	}
}

func TestValidFeatures(t *testing.T) {
	if !ValidFeatures(nil) || !ValidFeatures([]string{"rooms", "a-b_c9"}) {
		t.Error("valid lists rejected")
	}
	for _, bad := range []string{"", "Rooms", "1abc", "a b", strings.Repeat("a", 33)} {
		if ValidFeatures([]string{bad}) {
			t.Errorf("feature %q accepted", bad)
		}
	}
	if !ValidFeatures([]string{strings.Repeat("a", 32)}) {
		t.Error("32-byte feature rejected")
	}
	many := make([]string, 0, 33)
	for i := 0; i < 33; i++ {
		many = append(many, "f")
	}
	if !ValidFeatures(many[:32]) || ValidFeatures(many) {
		t.Error("count limit wrong")
	}
}

func TestMissing(t *testing.T) {
	got := Missing([]string{"rooms"}, []string{"b", "rooms", "a", "b"})
	if want := []string{"b", "a"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Missing = %v, want %v", got, want)
	}
	if Missing([]string{"x"}, nil) != nil {
		t.Error("nothing required must give nil")
	}
}

func TestFeaturesListsRoomsInvitesAndNameTakeover(t *testing.T) {
	if !reflect.DeepEqual(Features, []string{FeatureRooms, FeatureInvites, FeatureNameTakeover}) {
		t.Fatalf("Features = %v", Features)
	}
	if !ValidFeatures(Features) {
		t.Fatal("Features not valid")
	}
}

func TestNameTakeoverFeature(t *testing.T) {
	if !featurePattern.MatchString(FeatureNameTakeover) || FeatureNameTakeover != "name_takeover" {
		t.Fatalf("bad feature name %q", FeatureNameTakeover)
	}
	if len(BrokerRequires) != 0 || len(ClientRequires) != 0 {
		t.Fatal("requirement lists must stay empty")
	}
}
