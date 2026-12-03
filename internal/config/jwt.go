package config

import (
	"os"
	"strings"
)

// DevJWTSecretConfigured reports whether an operator explicitly set the
// publicly known development secret through the environment. The default
// (unset) is the same value, so only an explicit setting is an error: the
// process must refuse to start rather than sign tokens with a known key.
func DevJWTSecretConfigured() bool {
	for _, name := range []string{"JWT_SECRET", "AUTH_JWT_SECRET"} {
		if v, ok := os.LookupEnv(name); ok && strings.TrimSpace(v) == DevJWTSecret {
			return true
		}
	}
	return false
}
