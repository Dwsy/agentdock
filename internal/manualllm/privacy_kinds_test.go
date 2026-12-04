package manualllm

import "testing"

// TestPrivacyLabelsMapToConsoleKinds locks the contract between the two
// detectors (AstrLink Guard BIO tags and Magpie rule kinds) and the console's
// category switches. A detector label must land in the category the UI shows
// as on, otherwise a value is found and then silently sent in the clear.
func TestPrivacyLabelsMapToConsoleKinds(t *testing.T) {
	settings := defaultPrivacySettings(true)
	defaultOn := map[string]string{
		// model layer
		"EMAIL": "EMAIL", "PHONE": "PHONE", "ACCOUNT": "ACCOUNT",
		"PAYMENT_CARD": "PAYMENT_CARD", "COMMON_SECRET": "SECRET",
		"PRIVATE_PERSON": "PERSON", "PRIVATE_ADDRESS": "ADDRESS",
		// rule layer
		"ID_CARD": "ACCOUNT", "PASSPORT": "ACCOUNT", "BANK_CARD": "PAYMENT_CARD",
		"API_KEY": "SECRET", "PASSWORD": "SECRET", "TOKEN": "SECRET",
	}
	for label, want := range defaultOn {
		got := privacyKindForLabel(label)
		if got != want {
			t.Errorf("privacyKindForLabel(%q) = %q, want %q", label, got, want)
		}
		if !settings.coversLabel(label) {
			t.Errorf("default settings must cover %q (category %q)", label, want)
		}
	}

	defaultOff := []string{"IP_ADDRESS", "URL", "PRIVATE_DATE", "BIRTHDAY", "IP", "MAC"}
	for _, label := range defaultOff {
		if settings.coversLabel(label) {
			t.Errorf("default settings must not cover %q", label)
		}
	}

	// Turning a category on must cover every label that maps into it, even
	// when the label's own spelling is not the category name.
	settings.Kinds["IP_ADDRESS"] = true
	settings.Kinds["DATE"] = true
	for _, label := range []string{"IP_ADDRESS", "PRIVATE_DATE", "BIRTHDAY", "IP", "MAC"} {
		if !settings.coversLabel(label) {
			t.Errorf("enabled category must cover %q", label)
		}
	}

	// Turning a category off must let its labels through, including mapped ones.
	settings.Kinds["SECRET"] = false
	for _, label := range []string{"SECRET", "COMMON_SECRET", "API_KEY", "PASSWORD"} {
		if settings.coversLabel(label) {
			t.Errorf("disabled SECRET category must not cover %q", label)
		}
	}

	// An unknown label keeps its own uppercase name in the ledger instead of
	// being dropped, but no switch covers it, so it stays unmasked.
	if got := privacyKindForLabel("brand_new_kind"); got != "BRAND_NEW_KIND" {
		t.Errorf("unknown label = %q, want BRAND_NEW_KIND", got)
	}
	if settings.coversLabel("brand_new_kind") {
		t.Error("unknown label with no matching switch must not be masked")
	}
	if !settings.coversLabel("") {
		t.Error("an empty label is always masked")
	}
}

// TestPrivacyLabelCaseInsensitive guards the uppercase normalisation: the
// guard model emits lower-case BIO tags that privacyModel uppercases.
func TestPrivacyLabelCaseInsensitive(t *testing.T) {
	for _, label := range []string{"private_person", "PRIVATE_PERSON", "Api_Key", "api_key"} {
		if got := privacyKindForLabel(label); got != "PERSON" && got != "SECRET" {
			t.Errorf("unexpected category for %q: %q", label, got)
		}
	}
}
