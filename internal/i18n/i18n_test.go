package i18n

import (
	"regexp"
	"testing"
)

var fmtVerbRe = regexp.MustCompile(`%(?:[+#0 -]*\d*(?:\.\d+)?[vTtbcdoqxXUeEfFgGsp]|%)`)

func extractVerbs(s string) []string {
	raw := fmtVerbRe.FindAllString(s, -1)
	out := make([]string, 0, len(raw))
	for _, v := range raw {
		if v == "%%" {
			continue
		}
		out = append(out, v)
	}
	return out
}

func TestCatalogParity(t *testing.T) {
	en := Catalog(LangEN)
	ru := Catalog(LangRU)

	for k, vEN := range en {
		if vEN == "" {
			t.Errorf("EN key %q is empty", k)
		}
		vRU, ok := ru[k]
		if !ok {
			t.Errorf("RU catalog missing key %q", k)
			continue
		}
		if vRU == "" {
			t.Errorf("RU key %q is empty", k)
			continue
		}
		enVerbs := extractVerbs(vEN)
		ruVerbs := extractVerbs(vRU)
		if len(enVerbs) != len(ruVerbs) {
			t.Errorf("format verb count mismatch for %q: EN=%v RU=%v", k, enVerbs, ruVerbs)
		}
	}
	for k := range ru {
		if _, ok := en[k]; !ok {
			t.Errorf("RU catalog has extra key %q not in EN", k)
		}
	}
}

func TestNormalizeAndSwitch(t *testing.T) {
	cases := []struct {
		in   string
		want Lang
		ok   bool
	}{
		{"ru", LangRU, true},
		{"ru_RU.UTF-8", LangRU, true},
		{"RU", LangRU, true},
		{"en", LangEN, true},
		{"en_US.UTF-8", LangEN, true},
		{"C", "", false},
		{"", "", false},
	}
	for _, tc := range cases {
		got, ok := Normalize(tc.in)
		if got != tc.want || ok != tc.ok {
			t.Errorf("Normalize(%q) = (%q, %v), want (%q, %v)", tc.in, got, ok, tc.want, tc.ok)
		}
	}

	prev := Current()
	defer Set(prev)

	Set(LangRU)
	if got := T("nav.devices"); got != "Устройства" {
		t.Fatalf("expected Russian translation, got %q", got)
	}
	Set(LangEN)
	if got := T("nav.devices"); got != "Devices" {
		t.Fatalf("expected English translation, got %q", got)
	}
}
