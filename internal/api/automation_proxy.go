package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httputil"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const editorCookieName = "cogitor_editor"

func editorCookieValue(secret string, accountID int64, exp time.Time) string {
	payload := strconv.FormatInt(accountID, 10) + "." + strconv.FormatInt(exp.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	return payload + "." + hex.EncodeToString(mac.Sum(nil))
}

func editorCookieAccount(secret, value string, now time.Time) (int64, bool) {
	dot := strings.LastIndex(value, ".")
	if dot <= 0 || secret == "" {
		return 0, false
	}
	payload, got := value[:dot], value[dot+1:]
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(payload))
	expect := hex.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(got), []byte(expect)) {
		return 0, false
	}
	accountStr, expStr, ok := strings.Cut(payload, ".")
	if !ok {
		return 0, false
	}
	accountID, err := strconv.ParseInt(accountStr, 10, 64)
	exp, expErr := strconv.ParseInt(expStr, 10, 64)
	if err != nil || expErr != nil || accountID <= 0 || now.Unix() >= exp {
		return 0, false
	}
	return accountID, true
}

func editorProxy(upstream, secret string) http.Handler {
	target, err := url.Parse(upstream)
	if err != nil || target.Scheme == "" || target.Host == "" {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "editor unavailable", http.StatusBadGateway)
		})
	}
	proxy := &httputil.ReverseProxy{
		Rewrite: func(pr *httputil.ProxyRequest) {
			pr.SetURL(target)
			pr.SetXForwarded()
			// Node-RED's editor opens a WebSocket to /automation/ui/comms. Keep
			// the browser Host so the runtime accepts the upgrade.
			pr.Out.Host = pr.In.Host
			if pr.Out.Host == "" {
				pr.Out.Host = target.Host
			}
		},
		FlushInterval: -1,
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, _ error) {
			http.Error(w, "editor unavailable", http.StatusBadGateway)
		},
		ModifyResponse: func(resp *http.Response) error {
			if resp.StatusCode == http.StatusSwitchingProtocols {
				return nil
			}
			resp.Header.Set("X-Frame-Options", "SAMEORIGIN")
			resp.Header.Add("Content-Security-Policy", "frame-ancestors 'self'")
			return nil
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(editorCookieName)
		if err != nil || cookie.Value == "" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		if _, ok := editorCookieAccount(secret, cookie.Value, time.Now()); !ok {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		proxy.ServeHTTP(w, r)
	})
}

func editorReady(upstream string) bool {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get(strings.TrimRight(upstream, "/") + "/automation/ui/")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode < 500
}

func editorCookieSecure(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}
