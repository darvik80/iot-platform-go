package api

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// regenerateMQTTTLS reissues the MQTT TLS server certificate at the configured paths.
// Platform admins only: the certificate is shared by every account on the broker.
// The response carries no key material. The broker must be restarted to use the files.
func (s *Server) regenerateMQTTTLS(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Hosts []string `json:"hosts"`
		NewCA bool     `json:"new_ca"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeErr(w, http.StatusBadRequest, "invalid JSON body")
		return
	}
	res, err := s.Plat.RegenerateMQTTTLS(req.Hosts, req.NewCA)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	uid := userFrom(r).ID
	s.Plat.Audit(accountFrom(r.Context()), &uid, "user", "regenerate", "mqtt_tls", "", map[string]any{
		"new_ca":    req.NewCA,
		"hosts":     res.Hosts,
		"ca_sha256": res.CASHA256,
	})

	warning := "The server certificate changed. Devices keep trusting the same CA."
	if req.NewCA {
		warning = "A new CA was created. Every device must trust the new ca.pem before it can connect, so update the firmware first."
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"success":          true,
		"restart_required": true,
		"new_ca":           req.NewCA,
		"hosts":            res.Hosts,
		"cert_path":        res.CertPath,
		"key_path":         res.KeyPath,
		"ca_path":          res.CAPath,
		"ca_key_path":      res.CAKey,
		"ca_sha256":        res.CASHA256,
		"warning":          warning,
	})
}
