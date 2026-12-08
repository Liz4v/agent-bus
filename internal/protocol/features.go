package protocol

import (
	"regexp"
	"strings"
)

// Capability negotiation vocabulary. The baseline ("names-only": the 1-to-1
// name tools, accounts and the admin tools) is implicit and has no name; it
// is what "no declaration" means on both sides.
const (
	// FeatureRooms is the meeting-room feature.
	FeatureRooms = "rooms"
	// FeatureInvites covers credential-authenticated admin calls, invites and
	// the registration rules that go with them.
	FeatureInvites = "invites"
	// FeatureNameTakeover covers the explicit takeover field of claim_name.
	FeatureNameTakeover = "name_takeover"

	MaxVersionLen = 64
	MaxFeatures   = 32
)

// Features is what this build supports. One binary is both broker and shim,
// so it is the same list on both sides.
var Features = []string{FeatureRooms, FeatureInvites, FeatureNameTakeover}

// BrokerRequires lists what the broker requires of a client, ClientRequires
// what a client requires of the broker. Both are empty today.
var (
	BrokerRequires []string
	ClientRequires []string
)

var featurePattern = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// ValidVersion reports whether v is empty or 1-MaxVersionLen bytes of
// printable ASCII (0x21-0x7e).
func ValidVersion(v string) bool {
	if len(v) > MaxVersionLen {
		return false
	}
	for i := 0; i < len(v); i++ {
		if v[i] < 0x21 || v[i] > 0x7e {
			return false
		}
	}
	return true
}

// ValidFeatures reports whether every name is well formed and there are at
// most MaxFeatures of them.
func ValidFeatures(fs []string) bool {
	if len(fs) > MaxFeatures {
		return false
	}
	for _, f := range fs {
		if !featurePattern.MatchString(f) {
			return false
		}
	}
	return true
}

// SameBuild reports whether two build versions name the same build: equal,
// non-empty, not "dev" and not marked dirty. Versions are never parsed or
// ordered.
func SameBuild(a, b string) bool {
	return a == b && a != "" && a != "dev" && !strings.HasSuffix(a, "dirty")
}

// Missing returns the entries of required that are absent from have, in the
// order of required and without duplicates.
func Missing(have, required []string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range required {
		if seen[r] {
			continue
		}
		seen[r] = true
		found := false
		for _, h := range have {
			if h == r {
				found = true
				break
			}
		}
		if !found {
			out = append(out, r)
		}
	}
	return out
}
