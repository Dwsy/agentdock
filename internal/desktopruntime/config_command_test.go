package desktopruntime

import "testing"

func TestValidateConfigUpdate(t *testing.T) {
	valid := ConfigUpdateRequest{RuntimeRoot: "runtime", Port: 8765, LogLevel: "info"}
	if err := validateConfigUpdate(valid); err != nil {
		t.Fatalf("valid config rejected: %v", err)
	}

	validTTL := valid
	validTTL.OAuthAccessTokenTTL = "30d"
	if err := validateConfigUpdate(validTTL); err != nil {
		t.Fatalf("valid OAuth access token TTL rejected: %v", err)
	}
	validNeverTTL := valid
	validNeverTTL.OAuthAccessTokenTTL = "never"
	if err := validateConfigUpdate(validNeverTTL); err != nil {
		t.Fatalf("valid never-expiring OAuth access token TTL rejected: %v", err)
	}

	cases := []ConfigUpdateRequest{
		{Port: 8765, LogLevel: "info"},
		{RuntimeRoot: "runtime", Port: 0, LogLevel: "info"},
		{RuntimeRoot: "runtime", Port: 8765, LogLevel: "verbose"},
		{RuntimeRoot: "runtime", Port: 8765, LogLevel: "info", OAuthAccessTokenTTL: "59s"},
		{RuntimeRoot: "runtime", Port: 8765, LogLevel: "info", OAuthAccessTokenTTL: "1000000d"},
	}
	for _, request := range cases {
		if err := validateConfigUpdate(request); err == nil {
			t.Fatalf("invalid config accepted: %#v", request)
		}
	}
}
