package boot

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"
)

var minUIRe = regexp.MustCompile(`^\d+\.\d+\.\d+([-+][0-9A-Za-z.-]+)?$`)

// checkPlatformEnv validates the build and transport values that getVersion publishes; an invalid value fails start-up, never a request.
func checkPlatformEnv(builtAt, minUI, pushURL, collabURL string) error {
	if builtAt != "" {
		if _, err := time.Parse(time.RFC3339, builtAt); err != nil {
			return fmt.Errorf("BUILT_AT must be an RFC 3339 timestamp")
		}
	}
	if minUI != "" && !minUIRe.MatchString(minUI) {
		return fmt.Errorf("MIN_UI_VERSION must be a semantic version such as 1.2.3")
	}
	for name, v := range map[string]string{"PUSH_URL": pushURL, "COLLAB_URL": collabURL} {
		if v == "" {
			continue
		}
		u, err := url.Parse(v)
		if err != nil || u.Host == "" || u.User != nil || !(u.Scheme == "https" || u.Scheme == "wss") || strings.ContainsAny(v, " \t\r\n") {
			return fmt.Errorf("%s must be an https or wss URL without credentials", name)
		}
	}
	return nil
}
